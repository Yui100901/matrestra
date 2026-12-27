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

func (s *Service) registryOwner(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.ContainerTarget) (binding, Policy, error) {
	b, p, err := s.bind(ctx, tx, a, ref, "containers.image", api.GraphRef{}, false)
	if err != nil {
		return binding{}, Policy{}, err
	}
	if b.Host.Stage != "test" || s.Demand(ctx, tx, "containers.bind", projects.Scope(ref.ProjectID)) != nil {
		return binding{}, Policy{}, access.ErrDenied
	}
	return b, p, nil
}

func (s *Service) RegistryConfig(ctx context.Context, ref api.ContainerTarget) (api.RegistryConfig, error) {
	var out api.RegistryConfig
	err := s.Run(ctx, "containers.registry_config", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		_, p, err := s.registryOwner(ctx, tx, a, ref)
		if err != nil {
			return err
		}
		out.Target, out.PolicyRevision = ref, p.Revision
		if r := p.Registry; r != nil {
			out.Host, out.Repository, out.Username, out.PrivateIP = r.Host, r.Repository, r.Username, r.PrivateIP
			out.ReadOnly = !r.managed
			if r.managed {
				out.Credential, out.Version = r.Credential, r.Version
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
		if p.Registry == nil || v.Repository != "" || v.Username != "" || v.Credential != "" || v.PrivateIP != "" || v.Version != 0 {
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
		return s.Audit(ctx, tx, a, action, h.TargetID)
	})
	return api.Done{OK: err == nil}, err
}

func (s *Service) RegistryTags(ctx context.Context, in api.RegistryTagQuery) (api.RegistryTags, error) {
	var out api.RegistryTags
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	err := s.observe(ctx, in.Target, "containers.image", true, func(b binding, p Policy, guard Guard) error {
		if b.Host.PolicyRevision != in.PolicyRevision {
			return access.ErrConflict
		}
		return s.private(ctx, b, p, guard, func(c *registry.Client, secret []byte) error {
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
	return out, nil
}
