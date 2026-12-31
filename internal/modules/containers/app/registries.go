package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/registry"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const managedPrefix = "console-v1-"

var dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// A granted credential must never follow a change of recipient. The caller
// cannot choose an ID or substitute an origin for an existing vault target.
func registryIdentity(project string, r *Registry) string {
	raw, _ := json.Marshal([]string{project, r.Host, r.Repository, r.Username, r.PrivateIP})
	return managedPrefix + strings.TrimPrefix(domain.Sum(raw), "sha256:")
}

func registryDestination(v api.RegistryConfig) (*Registry, error) {
	u, err := url.Parse("https://" + v.Host)
	if err != nil || len(v.Host) > 259 || u.Host != v.Host || u.User != nil || u.Hostname() == "" || strings.HasSuffix(v.Host, ":") ||
		strings.TrimSpace(v.Username) != v.Username || strings.IndexFunc(v.Username, unicode.IsControl) >= 0 {
		return nil, access.ErrInvalid
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return nil, access.ErrInvalid
		}
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil {
		if !ip.IsGlobalUnicast() || ip.Zone() != "" || ip.Unmap().IsPrivate() && ip.String() != v.PrivateIP {
			return nil, access.ErrInvalid
		}
	} else {
		if !strings.Contains(u.Hostname(), ".") {
			return nil, access.ErrInvalid
		}
		for _, label := range strings.Split(u.Hostname(), ".") {
			if !dnsLabel.MatchString(label) {
				return nil, access.ErrInvalid
			}
		}
	}
	r := &Registry{Host: v.Host, Repository: v.Repository, Username: v.Username, Credential: v.Credential, Version: v.Version, PrivateIP: v.PrivateIP, managed: true}
	r.ID = registryIdentity(v.Target.ProjectID, r)
	c, err := registry.Open(r.server(), func(context.Context) error { return access.ErrDenied })
	if err != nil {
		return nil, access.ErrInvalid
	}
	c.Close()
	return r, nil
}

func loadRegistry(ctx context.Context, tx *sql.Tx, p *Policy) error {
	if err := loadRegistryRow(ctx, tx, p); err != nil {
		return err
	}
	if p.Engine == "" || p.Registry != nil {
		return nil
	}
	// An explicit per-engine registry takes precedence. Only a host without
	// its own association follows changes to the project's default.
	project := Policy{Space: p.Space, Project: p.Project}
	if err := loadRegistryRow(ctx, tx, &project); err != nil {
		return err
	}
	if project.Registry != nil {
		project.Registry.inherited = true
		p.Registry = project.Registry
	}
	// Encode the two independent revision counters without reusing a host
	// generation when switching between the default and an override.
	if project.Revision > 0 {
		if p.Revision >= 1<<26 || project.Revision >= 1<<27 {
			return access.ErrConflict
		}
		p.Revision += project.Revision << 26
	}
	return nil
}
func loadRegistryRow(ctx context.Context, tx *sql.Tx, p *Policy) error {
	var rev int64
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT revision,config FROM containers_registries
 WHERE space_id=? AND project_id=? AND fingerprint=? AND engine=?`, p.Space, p.Project, p.Fingerprint, p.Engine).Scan(&rev, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = json.Unmarshal(raw, &p.Registry); err != nil {
		return access.ErrConflict
	}
	if r := p.Registry; r != nil {
		if r.ID != registryIdentity(p.Project, r) || r.CAFile != "" {
			return access.ErrConflict
		}
		r.managed = true
	}
	// Keep the new generation even when cleared, invalidating all old reviews.
	p.Revision += rev
	return nil
}

// A repository is also useful before a deployment exists. This path never
// resolves a machine, calls SSH, or authorizes a Docker operation.
func (s *Service) projectRegistry(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.ContainerTarget, consume bool) (binding, Policy, error) {
	if ref.ProjectID == "" || ref.TargetID != "" || ref.Revision != 0 {
		return binding{}, Policy{}, access.ErrInvalid
	}
	project, err := s.read(ctx, tx, a, ref.ProjectID)
	if err != nil {
		return binding{}, Policy{}, err
	}
	stamp, err := s.GrantStamp(ctx, tx, a, projectChecks(ref.ProjectID, "containers.image")...)
	if err != nil {
		return binding{}, Policy{}, err
	}
	p := Policy{Space: a.Space, Project: ref.ProjectID}
	if err := loadRegistry(ctx, tx, &p); err != nil {
		return binding{}, Policy{}, err
	}
	b := binding{Host: api.ContainerHost{ContainerTarget: ref, PolicyRevision: p.Revision}, Actor: a, ProjectRevision: project.Revision, Grant: stamp, Policy: p.stamp(), Permission: "containers.image"}
	if consume {
		if err := s.registryGrant(ctx, tx, &b, p); err != nil {
			return binding{}, Policy{}, err
		}
	}
	return b, p, nil
}

func (s *Service) registryGrant(ctx context.Context, tx *sql.Tx, b *binding, p Policy) error {
	r := p.Registry
	if r == nil {
		return access.ErrDenied
	}
	b.Registry.Target = "registry." + r.ID
	if r.managed && r.Username == "" {
		return nil
	}
	var err error
	b.Registry, err = s.Vault.Resolve(ctx, tx, b.Actor, r.Credential, api.VaultUse{Purpose: "delivery", Kind: "connection", Target: b.Registry.Target, Version: r.Version})
	return err
}

func (s *Service) registryOwner(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.ContainerTarget) (binding, Policy, error) {
	if s.Demand(ctx, tx, "containers.bind", projects.Scope(ref.ProjectID)) != nil {
		return binding{}, Policy{}, access.ErrDenied
	}
	if ref.TargetID == "" {
		return s.projectRegistry(ctx, tx, a, ref, false)
	}
	b, p, err := s.bind(ctx, tx, a, ref, "containers.image", api.GraphRef{}, false)
	if err != nil {
		return binding{}, Policy{}, err
	}
	if b.Host.Stage != "test" {
		return binding{}, Policy{}, access.ErrDenied
	}
	return b, p, nil
}

func (s *Service) RegistryConfig(ctx context.Context, ref api.ContainerTarget) (api.RegistryConfig, error) {
	var out api.RegistryConfig
	err := s.Run(ctx, "containers.registry_config", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var p Policy
		var err error
		if ref.TargetID == "" {
			_, p, err = s.projectRegistry(ctx, tx, a, ref, false)
			out.ReadOnly = s.Demand(ctx, tx, "containers.bind", projects.Scope(ref.ProjectID)) != nil
		} else {
			_, p, err = s.registryOwner(ctx, tx, a, ref)
		}
		if err != nil {
			return err
		}
		out.Target, out.PolicyRevision = ref, p.Revision
		if r := p.Registry; r != nil {
			out.Host, out.Repository, out.Version = r.Host, r.Repository, r.Version
			out.ReadOnly = out.ReadOnly || !r.managed
			out.Inherited = r.inherited
			if !out.ReadOnly {
				out.Username, out.PrivateIP, out.Credential = r.Username, r.PrivateIP, r.Credential
			}
		}
		return nil
	})
	return out, err
}

func (s *Service) RegistryTarget(ctx context.Context, v api.RegistryConfig) (api.RegistryRecipient, error) {
	var out api.RegistryRecipient
	err := s.Run(ctx, "containers.registry_target", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		_, p, err := s.registryOwner(ctx, tx, a, v.Target)
		if err != nil {
			return err
		}
		if p.Revision != v.PolicyRevision || p.Registry != nil && !p.Registry.managed {
			return access.ErrConflict
		}
		r, err := registryDestination(v)
		if err != nil {
			return err
		}
		out.Target = "registry." + r.ID
		return nil
	})
	return out, err
}

type registryChange struct {
	Binding binding
	Next    *Registry
}

func (s *Service) registryPlan(ctx context.Context, tx *sql.Tx, a access.Subject, v api.RegistryConfig) (registryChange, error) {
	var change registryChange
	b, p, err := s.registryOwner(ctx, tx, a, v.Target)
	if err != nil {
		return change, err
	}
	if v.ReadOnly || p.Revision != v.PolicyRevision || p.Registry != nil && !p.Registry.managed {
		return change, access.ErrConflict
	}
	change.Binding = b
	if v.Host == "" {
		if p.Registry == nil || p.Registry.inherited || v.Repository != "" || v.Username != "" || v.Credential != "" || v.PrivateIP != "" || v.Version != 0 {
			return change, access.ErrInvalid
		}
		return change, nil
	}
	r, err := registryDestination(v)
	if err != nil {
		return change, err
	}
	if r.PrivateIP != "" && s.Check(ctx, tx, "platform.modules") != nil {
		return change, access.ErrDenied
	}
	if r.Username == "" {
		if r.Credential != "" || r.Version != 0 {
			return change, access.ErrInvalid
		}
	} else {
		if !object.MatchString(r.Credential) || r.Version <= 0 {
			return change, access.ErrInvalid
		}
		change.Binding.Registry, err = s.Vault.Resolve(ctx, tx, a, r.Credential, api.VaultUse{Purpose: "delivery", Kind: "connection", Target: "registry." + r.ID, Version: r.Version})
		if err != nil {
			return change, err
		}
	}
	change.Next = r
	return change, nil
}
func (s *Service) RegistryReview(ctx context.Context, v api.RegistryConfig) (api.Ticket, error) {
	return s.Acknowledge(ctx, "containers.registry", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.registryPlan(ctx, tx, a, v)
	})
}
func (s *Service) RegistryApply(ctx context.Context, in api.RegistryApply) (api.Done, error) {
	err := s.Run(ctx, "containers.registry", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		change, err := s.registryPlan(ctx, tx, a, in.Config)
		if err != nil {
			return err
		}
		if err = s.ConsumeImpact(ctx, tx, in.Token, "containers.registry", change); err != nil {
			return err
		}
		raw, err := json.Marshal(change.Next)
		if err != nil {
			return err
		}
		h := change.Binding.Host
		if _, err = tx.ExecContext(ctx, `INSERT INTO containers_registries(space_id,project_id,fingerprint,engine,revision,config)
 VALUES(?,?,?,?,1,?) ON CONFLICT(space_id,project_id,fingerprint,engine) DO UPDATE SET revision=revision+1,config=excluded.config`, a.Space, h.ProjectID, h.Fingerprint, h.Engine, raw); err != nil {
			return err
		}
		action := "containers.registry_set"
		if change.Next == nil {
			action = "containers.registry_clear"
		}
		if h.TargetID == "" {
			return s.Audit(ctx, tx, a, action, h.ProjectID)
		}
		return s.Audit(ctx, tx, a, action, h.TargetID)
	})
	return api.Done{OK: err == nil}, err
}

func (s *Service) RegistryTags(ctx context.Context, in api.RegistryTagQuery) (api.RegistryTags, error) {
	var out api.RegistryTags
	var observed binding
	var repo string
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	err := s.observe(ctx, in.Target, "containers.image", true, func(b binding, p Policy, guard Guard) error {
		if b.Host.PolicyRevision != in.PolicyRevision {
			return access.ErrConflict
		}
		return s.private(ctx, b, p, guard, func(c *registry.Client, secret []byte) error {
			observed, repo = b, p.Registry.Repository
			tags, next, err := c.Tags(ctx, secret, in.After)
			if err != nil {
				return err
			}
			out = api.RegistryTags{Tags: tags, Next: next}
			return nil
		})
	})
	if err != nil {
		return api.RegistryTags{}, err
	}
	s.rememberTags(observed, repo, in.After, out.Tags, "")
	return out, nil
}
