package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/modules/containers/registry"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

func (s *Service) List(ctx context.Context, in api.ContainerQuery) (api.ContainerPage, error) {
	out := api.ContainerPage{Targets: []api.ContainerHost{}, Items: []api.ContainerOperation{}}
	if in.Offset < 0 || in.ID != "" && in.Offset != 0 {
		return out, access.ErrInvalid
	}
	targets, err := s.Delivery.Targets(ctx, api.ProjectRef{ID: in.ProjectID})
	if err != nil {
		return out, err
	}
	err = s.LocalRead(ctx, "containers.list", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.read(ctx, tx, a, in.ProjectID); err != nil {
			return err
		}
		sc := projects.Scope(in.ProjectID)
		out.CanControl = s.Demand(ctx, tx, "containers.control", sc) == nil
		out.CanCapture = s.Demand(ctx, tx, "containers.capture", sc) == nil
		out.CanRestore = s.Demand(ctx, tx, "containers.restore", sc) == nil
		out.CanImage = s.Demand(ctx, tx, "containers.image", sc) == nil
		for _, v := range targets.Targets {
			if host, _, err := s.host(ctx, tx, a.Space, v); err == nil && host.ProjectID == in.ProjectID {
				out.Targets = append(out.Targets, host)
			}
		}
		if err := s.projectServers(ctx, tx, a, in.ProjectID, &out); err != nil {
			return err
		}
		for i, h := range out.Targets {
			if !h.DisabledImages && s.Demand(ctx, tx, "containers.archive", sc) == nil {
				out.Targets[i].CanWriteArchive = s.canPublish(ctx, tx, a, h.ContainerTarget)
			}
		}
		return s.records(ctx, tx, a, in, "", &out)
	})
	if err != nil {
		return api.ContainerPage{}, err
	}
	return out, nil
}

func (s *Service) records(ctx context.Context, tx *sql.Tx, a access.Subject, in api.ContainerQuery, target string, out *api.ContainerPage) error {
	// A transfer is personal, except when a project reconciler needs to
	// resolve an uncertain remote receipt. Exclude other users' receipts
	// before pagination so they also cannot affect the visible counts.
	manage := in.ProjectID != "" && s.reconcile(ctx, tx, api.ContainerHost{ContainerTarget: api.ContainerTarget{ProjectID: in.ProjectID}}) == nil
	images := in.ProjectID != "" && s.Demand(ctx, tx, "containers.image", projects.Scope(in.ProjectID)) == nil
	rows, err := tx.QueryContext(ctx, `SELECT snapshot FROM containers_operations
 WHERE space_id=? AND project_id=? AND (?='' OR json_extract(CAST(snapshot AS TEXT),'$.host.targetId')=?) AND (state!='preview' OR applicant=?) AND (?='' OR id=?)
 AND (json_type(CAST(snapshot AS TEXT),'$.transfer') IS NULL OR (? AND applicant=?) OR (? AND state IN ('review','running','queued')))
 ORDER BY created_at DESC,id DESC LIMIT 51 OFFSET ?`, a.Space, in.ProjectID, target, target, a.Member, in.ID, in.ID, images, a.Member, manage, in.Offset)
	if err != nil {
		return err
	}
	defer rows.Close()
	var items []operation
	for rows.Next() {
		if len(items) == 50 {
			out.More = true
			break
		}
		var raw []byte
		var o operation
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		if json.Unmarshal(raw, &o) != nil || o.ProjectID != in.ProjectID || o.Binding.Actor.Space != a.Space || target != "" && o.Host.TargetID != target {
			return access.ErrConflict
		}
		items = append(items, o)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	for _, o := range items {
		out.Items = append(out.Items, s.display(ctx, tx, a, o))
	}
	return nil
}

func (s *Service) reconcile(ctx context.Context, tx *sql.Tx, h api.ContainerHost) error {
	if h.ProjectID == "" {
		return s.Demand(ctx, tx, "containers.bind", serverScope(strings.TrimPrefix(h.TargetID, serverPrefix)))
	}
	return s.Demand(ctx, tx, "delivery.reconcile", projects.Scope(h.ProjectID))
}

func (s *Service) display(ctx context.Context, tx *sql.Tx, a access.Subject, o operation) api.ContainerOperation {
	v := o.ContainerOperation
	if v.Registration != nil && !s.visibleImageProduct(ctx, tx, a, o) {
		v.Registration = nil
	}
	if v.Dockerfile != nil && !s.canReadDockerfile(ctx, tx, a, o) {
		v.Dockerfile, v.ArtifactID, v.Digest, v.Bytes = nil, "", "", 0
	}
	v.Actions = []string{}
	if v.State == "review" || v.State == "running" || v.State == "queued" || v.State == "inspecting" {
		if active, err := s.Bus.ActiveJob(ctx, tx, a.Space, o.Job); err == nil && !active && s.reconcile(ctx, tx, v.Host) == nil {
			if v.Kind == "restore" || v.Kind == "deploy" || v.Kind == "create" || v.Kind == "compose" {
				v.Actions = append(v.Actions, "inspect")
			}
			v.Actions = append(v.Actions, "abandon")
		}
		return v
	}
	if s.Bus.Now().UnixMilli() >= v.ExpiresAt {
		return v
	}
	scope := projects.Scope(v.ProjectID)
	if v.ProjectID == "" {
		scope = serverScope(strings.TrimPrefix(v.Host.TargetID, serverPrefix))
	}
	if a == o.Binding.Actor && v.State == "preview" && s.Demand(ctx, tx, o.Binding.Permission, scope) == nil {
		v.Actions = append(v.Actions, "execute")
	}
	return v
}

func projectInventory(host api.ContainerHost, v engine.Inventory) api.ContainerInventory {
	out := api.ContainerInventory{Host: host, Containers: []api.ContainerItem{}, Images: []api.ContainerImage{}, Volumes: []api.ContainerVolume{}}
	for _, x := range v.Containers {
		item := api.ContainerItem{Config: x.Config, Ports: append([]string{}, x.Ports...), StartedAt: x.StartedAt, FinishedAt: x.FinishedAt, RestartCount: x.RestartCount, ExitCode: x.ExitCode, AutoRemove: x.AutoRemove,
			ID: x.ID, Name: x.Name, Image: x.Image, State: x.State, Health: x.Health, User: sanitize.Redact(x.User), WorkingDir: sanitize.Redact(x.WorkingDir),
			Network: x.Network, Restart: x.Restart, ReadOnly: x.ReadOnly, Privileged: x.Privileged, Arguments: x.Arguments, Environment: x.Environment, Mounts: []api.ContainerMount{}}
		for _, m := range x.Mounts {
			item.Mounts = append(item.Mounts, api.ContainerMount{Type: m.Type, Name: m.Name, Destination: m.Destination, Access: m.Access})
		}
		out.Containers = append(out.Containers, item)
	}
	for _, i := range v.Images {
		out.Images = append(out.Images, api.ContainerImage{Layers: i.Layers, ID: i.ID, Platform: i.Platform, Size: i.Size, CreatedAt: i.CreatedAt, Tags: append([]string{}, i.Tags...), Digests: append([]string{}, i.Digests...)})
	}
	for _, m := range v.Volumes {
		out.Volumes = append(out.Volumes, api.ContainerVolume{Name: m.Name, Driver: m.Driver, Local: m.Local,
			Managed: m.Managed, Identity: m.Identity})
	}
	return out
}

func (s *Service) observe(ctx context.Context, ref api.ContainerTarget, point string, useRegistry bool, do func(binding, Policy, Guard) error) error {
	var b binding
	var p Policy
	err := s.Run(ctx, "containers.observe", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		if useRegistry && ref.TargetID == "" && point == "containers.image" {
			b, p, err = s.projectRegistry(ctx, tx, a, ref, true)
			if err != nil {
				return err
			}
			return s.Audit(ctx, tx, a, "containers.registry_read", ref.ProjectID)
		}
		b, p, err = s.bind(ctx, tx, a, ref, point, api.GraphRef{}, useRegistry)
		if err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "containers.observe", ref.TargetID)
	})
	if err != nil {
		return err
	}
	if err = do(b, p, s.guard(b)); err != nil {
		return access.ErrConflict
	}
	return s.Run(ctx, "containers.observed", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if a != b.Actor {
			return access.ErrDenied
		}
		_, err := s.recheck(ctx, tx, b)
		return err
	})
}

func (s *Service) Inventory(ctx context.Context, in api.ContainerTarget) (api.ContainerInventory, error) {
	return s.inventory(ctx, in, false)
}
func (s *Service) Report(ctx context.Context, in api.ContainerTarget) (api.ContainerInventory, error) {
	return s.inventory(ctx, in, true)
}
func (s *Service) inventory(ctx context.Context, in api.ContainerTarget, report bool) (api.ContainerInventory, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	var out api.ContainerInventory
	var observed binding
	err := s.observe(ctx, in, "containers.read", false, func(b binding, p Policy, guard Guard) error {
		observed = b
		return s.Connect(ctx, b.Actor, b.Machine, p, guard, func(c Engine) error {
			v, err := c.Inventory(ctx)
			if err == nil {
				out = projectInventory(b.Host, v)
				if report {
					reader, ok := c.(interface {
						Report(context.Context) api.DockerReport
					})
					if !ok {
						return access.ErrDenied
					}
					resources := reader.Report(ctx)
					out.Report = &resources
				}
			}
			if err != nil {
				return err
			}
			return s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error { return loadRetention(ctx, tx, b.Actor.Space, &out) })
		})
	})
	if err != nil {
		return api.ContainerInventory{}, err
	}
	s.rememberImages(observed, out.Images)
	return out, nil
}

func (s *Service) private(ctx context.Context, b binding, p Policy, guard Guard, do func(*registry.Client, []byte) error) error {
	projectOnly := b.Host.TargetID == "" && b.Host.Revision == 0 && p.Engine == "" && p.Fingerprint == ""
	if p.Registry == nil || (!projectOnly && b.Host.Stage != "test") || b.Registry.Target != "registry."+p.Registry.ID {
		return access.ErrDenied
	}
	withRegistry := func(secret []byte) error {
		c, err := registry.Open(p.Registry.server(), func(ctx context.Context) error { return s.Bus.DB.Write(ctx, guard) })
		if err != nil {
			return err
		}
		defer c.Close()
		if err = c.Login(ctx, secret); err != nil {
			return err
		}
		return do(c, secret)
	}
	if p.Registry.managed && p.Registry.Username == "" {
		return withRegistry(nil)
	}
	if b.Registry.ReferenceID == "" {
		return access.ErrDenied
	}
	return s.Vault.WithConsumer(ctx, b.Actor, p.Registry.Credential, b.Registry, guard, withRegistry)
}

func (s *Service) Resolve(ctx context.Context, in api.RegistryQuery) (api.RegistryPin, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var out api.RegistryPin
	var observed binding
	var repo string
	err := s.observe(ctx, in.Target, "containers.image", true, func(b binding, p Policy, guard Guard) error {
		if (in.Target.TargetID == "" || in.PolicyRevision != 0) && in.PolicyRevision != b.Host.PolicyRevision {
			return access.ErrConflict
		}
		return s.private(ctx, b, p, guard, func(c *registry.Client, password []byte) error {
			observed, repo = b, p.Registry.Repository
			pin, err := c.Resolve(ctx, password, in.Tag)
			if err != nil {
				return err
			}
			if in.Target.TargetID == "" {
				platform, err := c.Platform(ctx, password, pin)
				if err != nil {
					return err
				}
				out = api.RegistryPin{Digest: pin, Platform: platform}
				return nil
			}
			img, err := c.Pull(ctx, password, pin, b.Host.Platform)
			if err != nil {
				return err
			}
			defer img.Close()
			out = api.RegistryPin{Digest: pin, Platform: b.Host.Platform}
			return nil
		})
	})
	if err != nil {
		return api.RegistryPin{}, err
	}
	s.rememberTags(observed, repo, "pin:"+in.Tag, []string{in.Tag}, out.Digest)
	return out, nil
}
