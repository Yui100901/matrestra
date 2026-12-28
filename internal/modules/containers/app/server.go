package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"golang.org/x/crypto/ssh"
)

const serverPrefix = "server."

var runtimeUser = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,31}(:[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,31})?$`)
var dockerSocket = regexp.MustCompile(`^/(var/)?run/(user/[0-9]+/)?docker\.sock$`)

type serverPolicy struct {
	api.ServerDockerReview
	SSH api.SSHRef
}

func serverScope(id string) api.Scope { return nodes.Scope(api.Node{ID: id, Kind: "server"}) }
func serverSetting(ctx context.Context, tx *sql.Tx, space, id string) (serverPolicy, error) {
	var p serverPolicy
	var data []byte
	err := tx.QueryRowContext(ctx, "SELECT config FROM containers_servers WHERE space_id=? AND server_id=?", space, id).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	if json.Unmarshal(data, &p) != nil || p.Config.ServerID != id || p.Config.Revision < 1 {
		return serverPolicy{}, access.ErrConflict
	}
	return p, nil
}

func (s *Service) serverRead(ctx context.Context, tx *sql.Tx, a access.Subject, id string) error {
	if s.Freeze == nil || !object.MatchString(id) || s.Bus.Require(ctx, tx, "containers") != nil {
		return access.ErrDenied
	}
	for _, point := range []string{"nodes.read", "ssh.read", "containers.read"} {
		if err := s.Background(ctx, tx, a, point, serverScope(id)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) ServerDocker(ctx context.Context, in api.NodeRef) (api.ServerDocker, error) {
	var out api.ServerDocker
	err := s.Run(ctx, "containers.server", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.serverRead(ctx, tx, a, in.ID); err != nil {
			return err
		}
		p, err := serverSetting(ctx, tx, a.Space, in.ID)
		if err != nil {
			return err
		}
		out.CanBind = s.Demand(ctx, tx, "containers.bind", serverScope(in.ID)) == nil
		out.Config = p.Config
		if out.Config.Revision == 0 {
			out.Config = api.ServerDockerConfig{ServerID: in.ID, Socket: "/var/run/docker.sock"}
		}
		out.Engine, out.Platform = p.Engine, p.Platform
		m, err := s.Freeze(ctx, tx, a, in.ID)
		if err != nil {
			return nil
		}
		out.User, out.Fingerprint = m.Binding.User, m.Binding.Trusted.Fingerprint
		for _, preset := range s.Policies {
			if preset.Fingerprint == out.Fingerprint {
				out.Preset = true
				out.CanBind = false
				return nil
			}
		}
		out.Target = api.ContainerTarget{TargetID: serverPrefix + in.ID, Revision: p.Config.Revision}
		if p.Config.Enabled {
			_, _, err = s.bindServer(ctx, tx, a, out.Target, "containers.read", api.GraphRef{}, false)
			out.Ready = err == nil
			out.CanControl = out.Ready && p.Config.Control && s.Demand(ctx, tx, "containers.control", serverScope(in.ID)) == nil
			out.CanImage = out.Ready && p.Config.Images && s.Demand(ctx, tx, "containers.image", serverScope(in.ID)) == nil
			out.CanArchive = out.CanImage && s.Demand(ctx, tx, "containers.archive", serverScope(in.ID)) == nil
			out.CanWriteArchive = out.CanArchive && s.canPublish(ctx, tx, a, out.Target)
		}
		return nil
	})
	return out, err
}

type serverChange struct {
	Before  serverPolicy
	After   serverPolicy
	Machine remote.Target
}

func (s *Service) planServer(ctx context.Context, tx *sql.Tx, a access.Subject, in api.ServerDockerReview) (serverChange, error) {
	var d serverChange
	v := in.Config
	if err := s.serverRead(ctx, tx, a, v.ServerID); err != nil {
		return d, err
	}
	if err := s.Background(ctx, tx, a, "containers.bind", serverScope(v.ServerID)); err != nil {
		return d, err
	}
	p, err := serverSetting(ctx, tx, a.Space, v.ServerID)
	if err != nil {
		return d, err
	}
	if p.Config.Revision != v.Revision {
		return d, access.ErrConflict
	}
	d.Before = p
	if !v.Enabled {
		saved := p.Config
		if !saved.Enabled {
			return d, access.ErrInvalid
		}
		saved.Enabled = false
		if saved != v {
			return d, access.ErrInvalid
		}
		d.After = p
		d.After.Config = saved
		return d, nil
	}
	if !engine.ValidSocket(v.Socket) || !dockerSocket.MatchString(v.Socket) || v.RuntimeUser != "" && !runtimeUser.MatchString(v.RuntimeUser) || v.Transfer && v.ProjectID == "" {
		return d, access.ErrInvalid
	}
	if v.ProjectID != "" {
		if _, err = s.read(ctx, tx, a, v.ProjectID); err != nil {
			return d, err
		}
		if err = s.Background(ctx, tx, a, "containers.bind", projects.Scope(v.ProjectID)); err != nil {
			return d, err
		}
	}
	m, err := s.Freeze(ctx, tx, a, v.ServerID)
	if err != nil {
		return d, err
	}
	if m.Binding.NodeID != v.ServerID || !fingerprint.MatchString(m.Binding.Trusted.Fingerprint) || m.Binding.User == "" {
		return d, access.ErrConflict
	}
	d.Machine = m
	in.Token = ""
	in.Fingerprint, in.User = m.Binding.Trusted.Fingerprint, m.Binding.User
	d.After = serverPolicy{ServerDockerReview: in, SSH: m.Binding.SSHRef}
	if in.Engine == "" {
		return d, nil
	}
	if !engineID.MatchString(in.Engine) || !domain.Platform(in.Platform) {
		return d, access.ErrInvalid
	}
	for _, preset := range s.Policies {
		if preset.Engine == in.Engine || preset.Fingerprint == in.Fingerprint {
			return d, access.ErrConflict
		}
	}
	var duplicate bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM containers_servers WHERE (engine=?1 OR fingerprint=?2)
 AND (space_id!=?3 OR server_id!=?4) UNION ALL SELECT 1 FROM containers_hosts WHERE (engine=?1 OR fingerprint=?2)
 AND NOT (space_id=?3 AND project_id=?5 AND fingerprint=?2 AND engine=?1))`, in.Engine, in.Fingerprint, a.Space, v.ServerID, v.ProjectID).Scan(&duplicate); err != nil {
		return d, err
	}
	if duplicate {
		return d, access.ErrConflict
	}
	return d, nil
}

func (s *Service) ServerDockerReview(ctx context.Context, v api.ServerDockerConfig) (api.ServerDockerReview, error) {
	in := api.ServerDockerReview{Config: v}
	var change serverChange
	var actor access.Subject
	err := s.Run(ctx, "containers.server_check", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		actor = a
		var err error
		change, err = s.planServer(ctx, tx, a, in)
		if err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "containers.server_check", v.ServerID)
	})
	if err != nil {
		return api.ServerDockerReview{}, err
	}
	if v.Enabled {
		guard := func(ctx context.Context, tx *sql.Tx) error {
			current, err := s.planServer(ctx, tx, actor, in)
			if err != nil {
				return err
			}
			if current != change {
				return access.ErrConflict
			}
			return nil
		}
		call, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		var identity engine.Identity
		err = s.Discover(call, actor, change.Machine, guard, func(c *ssh.Client) error {
			var err error
			identity, err = engine.DiscoverSocket(call, c.DialContext, v.Socket)
			return err
		})
		if err != nil {
			return api.ServerDockerReview{}, access.ErrConflict
		}
		change.After.Engine, change.After.Platform = identity.ID, identity.Platform
	}
	in = change.After.ServerDockerReview
	ticket, err := s.Acknowledge(ctx, "containers.server_apply", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		current, err := s.planServer(ctx, tx, a, in)
		if err != nil {
			return nil, err
		}
		if actor != a || current != change {
			return nil, access.ErrConflict
		}
		return current, nil
	})
	if err != nil {
		return api.ServerDockerReview{}, err
	}
	in.Token = ticket.Token
	return in, nil
}

func (s *Service) ServerDockerApply(ctx context.Context, in api.ServerDockerReview) (api.Done, error) {
	err := s.Run(ctx, "containers.server_apply", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		change, err := s.planServer(ctx, tx, a, in)
		if err != nil {
			return err
		}
		token := in.Token
		in.Token = ""
		if change.After.ServerDockerReview != in {
			return access.ErrConflict
		}
		if err = s.ConsumeImpact(ctx, tx, token, "containers.server_apply", change); err != nil {
			return err
		}
		p := change.After
		p.Config.Revision++
		raw, err := json.Marshal(p)
		if err != nil {
			return err
		}
		// Existing project bindings can only be adopted by the same project after a live identity check.
		if p.Config.Enabled && p.Config.ProjectID != "" {
			if _, err = tx.ExecContext(ctx, "DELETE FROM containers_hosts WHERE space_id=? AND project_id=? AND engine=? AND fingerprint=?", a.Space, p.Config.ProjectID, p.Engine, p.Fingerprint); err != nil {
				return err
			}
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO containers_servers(space_id,server_id,revision,enabled,engine,fingerprint,config)
 VALUES(?,?,?,?,?,?,?) ON CONFLICT(space_id,server_id) DO UPDATE SET revision=excluded.revision,enabled=excluded.enabled,
 engine=excluded.engine,fingerprint=excluded.fingerprint,config=excluded.config`, a.Space, p.Config.ServerID, p.Config.Revision, p.Config.Enabled, p.Engine, p.Fingerprint, raw); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "containers.server_apply", p.Config.ServerID)
	})
	return api.Done{OK: err == nil}, err
}

func permitted(p Policy, point, user string) bool {
	if p.Server == nil {
		return user != "root"
	}
	if p.serverUser != user {
		return false
	}
	switch point {
	case "containers.read":
		return true
	case "containers.control":
		return p.Server.Control
	case "containers.image", "containers.archive":
		return p.Server.Images
	case "containers.restore", "containers.capture":
		return p.Server.Transfer
	}
	return false
}

func (s *Service) serverHost(ctx context.Context, tx *sql.Tx, space string, v serverPolicy, ref api.ContainerTarget, name, stage string, cred int64) (api.ContainerHost, Policy, error) {
	var p Policy
	if !v.Config.Enabled || ref.ProjectID != "" && ref.ProjectID != v.Config.ProjectID {
		return api.ContainerHost{}, p, access.ErrDenied
	}
	for _, preset := range s.Policies {
		if preset.Engine == v.Engine || preset.Fingerprint == v.Fingerprint {
			return api.ContainerHost{}, p, access.ErrConflict
		}
	}
	p = Policy{Space: space, Project: ref.ProjectID, Fingerprint: v.Fingerprint, Engine: v.Engine, Socket: v.Config.Socket, Revision: v.Config.Revision, Platform: v.Platform, Server: &v.Config, serverUser: v.User, ssh: v.SSH}
	h := api.ContainerHost{ContainerTarget: ref, Name: name, Stage: stage, Engine: v.Engine, Fingerprint: v.Fingerprint, CredentialVersion: cred, Platform: v.Platform}
	h.DisabledControl, h.DisabledImages, h.DisabledTransfer = !v.Config.Control, !v.Config.Images, !v.Config.Transfer
	if stage == "test" && ref.ProjectID != "" && v.Config.Images {
		if err := loadRegistry(ctx, tx, &p); err != nil {
			return api.ContainerHost{}, Policy{}, err
		}
		if p.Registry != nil {
			h.Registry = p.Registry.Host + "/" + p.Registry.Repository
			h.RegistryVersion = p.Registry.Version
		}
	}
	h.PolicyRevision = p.Revision
	return h, p, nil
}

func (s *Service) bindServer(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.ContainerTarget, point string, g api.GraphRef, useRegistry bool) (binding, Policy, error) {
	var b binding
	var p Policy
	id, ok := strings.CutPrefix(ref.TargetID, serverPrefix)
	if !ok || ref.Revision < 1 || s.Freeze == nil {
		return b, p, access.ErrInvalid
	}
	scope := serverScope(id)
	checks := []access.ObjectCheck{{Point: "nodes.read", Target: scope}, {Point: "ssh.read", Target: scope}, {Point: "ssh.use", Target: scope}, {Point: "vault.use"}}
	if ref.ProjectID == "" {
		if useRegistry || g.ID != "" || point != "containers.read" && point != "containers.control" && point != "containers.image" && point != "containers.archive" {
			return b, p, access.ErrDenied
		}
		if err := s.serverRead(ctx, tx, a, id); err != nil {
			return b, p, err
		}
		checks = append(checks, access.ObjectCheck{Point: "containers.read", Target: scope})
		if point != "containers.read" {
			checks = append(checks, access.ObjectCheck{Point: point, Target: scope})
		}
	} else {
		proj, err := s.read(ctx, tx, a, ref.ProjectID)
		if err != nil {
			return b, p, err
		}
		b.ProjectRevision = proj.Revision
		checks = append(checks, projectChecks(ref.ProjectID)...)
		if point != "containers.read" {
			checks = append(checks, access.ObjectCheck{Point: point, Target: projects.Scope(ref.ProjectID)})
		}
	}
	stamp, err := s.GrantStamp(ctx, tx, a, checks...)
	if err != nil {
		return b, p, err
	}
	v, err := serverSetting(ctx, tx, a.Space, id)
	if err != nil {
		return b, p, err
	}
	if v.Config.Revision != ref.Revision {
		return b, p, access.ErrConflict
	}
	m, err := s.Freeze(ctx, tx, a, id)
	if err != nil {
		return b, p, err
	}
	if m.Binding.SSHRef != v.SSH || m.Binding.Trusted.Fingerprint != v.Fingerprint || m.Binding.User != v.User {
		return b, p, access.ErrConflict
	}
	host, p, err := s.serverHost(ctx, tx, a.Space, v, ref, m.Binding.Address, "test", m.Binding.Version)
	if err != nil {
		return b, p, err
	}
	if !permitted(p, point, v.User) {
		return b, p, access.ErrDenied
	}
	b.Host, b.Actor, b.Machine, b.Grant, b.Policy, b.Permission, b.Graph, b.RuntimeUser = host, a, m, stamp, p.stamp(), point, g, v.Config.RuntimeUser
	if useRegistry {
		err = s.registryGrant(ctx, tx, &b, p)
	}
	return b, p, err
}

func (s *Service) ServerDockerRecords(ctx context.Context, q api.ServerDockerQuery) (api.ContainerPage, error) {
	out := api.ContainerPage{Targets: []api.ContainerHost{}, Items: []api.ContainerOperation{}}
	if q.Offset < 0 || q.ID != "" && q.Offset != 0 {
		return out, access.ErrInvalid
	}
	err := s.Run(ctx, "containers.server_records", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.serverRead(ctx, tx, a, q.ServerID); err != nil {
			return err
		}
		return s.records(ctx, tx, a, api.ContainerQuery{ID: q.ID, Offset: q.Offset}, serverPrefix+q.ServerID, &out)
	})
	if err != nil {
		return api.ContainerPage{}, err
	}
	return out, nil
}

func (s *Service) projectServers(ctx context.Context, tx *sql.Tx, a access.Subject, project string, out *api.ContainerPage) error {
	rows, err := tx.QueryContext(ctx, "SELECT server_id,revision FROM containers_servers WHERE space_id=? AND enabled=1 AND json_extract(CAST(config AS TEXT),'$.config.projectId')=? ORDER BY server_id", a.Space, project)
	if err != nil {
		return err
	}
	defer rows.Close()
	var refs []api.ContainerTarget
	for rows.Next() {
		var id string
		var rev int64
		if err = rows.Scan(&id, &rev); err != nil {
			return err
		}
		refs = append(refs, api.ContainerTarget{ProjectID: project, TargetID: serverPrefix + id, Revision: rev})
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, target := range out.Targets {
		seen[target.Engine] = true
	}
	for _, ref := range refs {
		b, _, err := s.bindServer(ctx, tx, a, ref, "containers.read", api.GraphRef{}, false)
		if err == nil && !seen[b.Host.Engine] {
			out.Targets = append(out.Targets, b.Host)
		}
	}
	return nil
}
