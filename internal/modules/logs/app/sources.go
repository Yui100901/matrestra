package app

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/modules/logs/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

// Adapter separates a viewer's permission to see the underlying resource
// from the reviewed collector's permission to read it on their behalf.
type DeploymentChecks func(context.Context, *sql.Tx, string, api.LogSource, bool) ([]access.ObjectCheck, error)
type Adapter struct {
	deployment DeploymentChecks
	local      func(context.Context, *sql.Tx, string, string, contract.Cursor) (contract.Batch, error)
	Module     string
	Resources  func(context.Context, *sql.Tx, string, api.LogSource) ([]access.ObjectCheck, error)
	Freeze     func(context.Context, *sql.Tx, access.Subject, api.LogSource) (string, error)
	Read       func(context.Context, Collection, contract.Cursor, func(context.Context, *sql.Tx) error) (contract.Batch, error)
}
type Collection struct {
	Generations [2]int64
	Source      api.LogSource
	Actor       access.Subject
	Identity    string
}
type Service struct {
	access.Runtime
	Providers   map[string]Adapter
	Deployment  DeploymentChecks
	ServiceName func(context.Context, *sql.Tx, string, string) (string, error)
	history     cipher.AEAD
	pool        registry
}

func Targets(ctx context.Context, tx *sql.Tx, space string) ([]module.Target, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id,revision,kind,target FROM log_sources WHERE space_id=? ORDER BY id", space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []module.Target
	for rows.Next() {
		var v api.LogSource
		if err := rows.Scan(&v.ID, &v.Revision, &v.Kind, &v.Target); err != nil {
			return nil, err
		}
		out = append(out, module.Target{Space: space, Object: api.Object{ID: v.ID, Revision: v.Revision, Scope: contract.Scope(v)}})
	}
	return out, rows.Err()
}
func get(ctx context.Context, tx *sql.Tx, space, id string) (Collection, error) {
	return getSummary(ctx, tx, space, id, &api.LogSummary{})
}

// Keep activity outside Collection. It is not part of the frozen authority
// shared by subscriptions and must not invalidate a live cursor.
func getSummary(ctx context.Context, tx *sql.Tx, space, id string, v *api.LogSummary) (Collection, error) {
	var c Collection
	var raw, actor []byte
	err := tx.QueryRowContext(ctx, "SELECT source,actor,identity,attempted_at,collected_at,collection_state FROM log_sources WHERE space_id=? AND id=?", space, id).Scan(&raw, &actor, &c.Identity, &v.AttemptedAt, &v.CollectedAt, &v.CollectionState)
	if errors.Is(err, sql.ErrNoRows) {
		return c, access.ErrDenied
	}
	if err != nil {
		return c, err
	}
	if err = json.Unmarshal(raw, &c.Source); err != nil {
		return c, err
	}
	if err = json.Unmarshal(actor, &c.Actor); err != nil {
		return c, err
	}
	if c.Actor.Space != space || c.Source.ID != id {
		return Collection{}, access.ErrDenied
	}
	return c, nil
}

func (s *Service) provider(ctx context.Context, tx *sql.Tx, kind string) (Adapter, error) {
	p, ok := s.Providers[kind]
	if !ok || p.Resources == nil || p.Freeze == nil || p.Read == nil || s.Bus.Require(ctx, tx, p.Module) != nil {
		return Adapter{}, access.ErrDenied
	}
	p.deployment = s.Deployment
	return p, nil
}

// Every underlying resource must remain visible. The same checks are
// stamped into the viewer's subscription, including after a cache hit.
func (p Adapter) checks(ctx context.Context, tx *sql.Tx, space string, v api.LogSource) ([]access.ObjectCheck, error) {
	return p.resourceChecks(ctx, tx, space, v, false)
}

// Authorized managers may still see the name of a stale binding in the list
// to stop or reapprove it. Reading and saving always require the current revision.
func (p Adapter) resourceChecks(ctx context.Context, tx *sql.Tx, space string, v api.LogSource, summary bool) ([]access.ObjectCheck, error) {
	checks, err := p.Resources(ctx, tx, space, v)
	if err != nil || len(checks) == 0 {
		return nil, access.ErrDenied
	}
	if v.DeploymentID != "" {
		if p.deployment == nil {
			return nil, access.ErrDenied
		}
		extra, err := p.deployment(ctx, tx, space, v, summary)
		if err != nil || len(extra) == 0 {
			return nil, access.ErrDenied
		}
		checks = append(checks, extra...)
	}
	return checks, nil
}

func (s *Service) visible(ctx context.Context, tx *sql.Tx, p Adapter, space string, v api.LogSource, summary bool) bool {
	checks, err := p.resourceChecks(ctx, tx, space, v, summary)
	if err != nil {
		return false
	}
	for _, check := range checks {
		if s.Demand(ctx, tx, check.Point, check.Target) != nil {
			return false
		}
	}
	return true
}

func (s *Service) collectible(ctx context.Context, tx *sql.Tx, c Collection) error {
	if !c.Source.Enabled || s.Bus.Require(ctx, tx, "logs") != nil {
		return access.ErrDenied
	}
	p, err := s.provider(ctx, tx, c.Source.Kind)
	if err != nil {
		return err
	}
	if err = s.Background(ctx, tx, c.Actor, "logs.collect", contract.Scope(c.Source)); err != nil {
		return err
	}
	if c.Source.DeploymentID != "" {
		checks, err := p.checks(ctx, tx, c.Actor.Space, c.Source)
		if err != nil {
			return err
		}
		for _, check := range checks {
			if err = s.Background(ctx, tx, c.Actor, check.Point, check.Target); err != nil {
				return err
			}
		}
	}
	identity, err := p.Freeze(ctx, tx, c.Actor, c.Source)
	if err != nil || identity == "" || identity != c.Identity {
		return access.ErrDenied
	}
	return nil
}

func (s *Service) List(ctx context.Context) (api.LogSources, error) {
	out := api.LogSources{Items: []api.LogSummary{}, Kinds: []string{}}
	err := s.LocalRead(ctx, "logs.list", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := s.ScopeFilter(ctx, tx, "logs.read")
		if err != nil {
			return err
		}
		for kind := range s.Providers {
			if _, err := s.provider(ctx, tx, kind); err == nil {
				out.Kinds = append(out.Kinds, kind)
			}
		}
		slices.Sort(out.Kinds)
		targets, err := Targets(ctx, tx, a.Space)
		if err != nil {
			return err
		}
		for _, t := range targets {
			sc := t.Object.Scope
			if !allow(sc) {
				continue
			}
			var v api.LogSummary
			c, err := getSummary(ctx, tx, a.Space, t.Object.ID, &v)
			if err != nil {
				return err
			}
			v.LogSource = c.Source
			v.CanManage = s.Demand(ctx, tx, "logs.manage", sc) == nil
			p, err := s.provider(ctx, tx, c.Source.Kind)
			if err == nil {
				if !s.visible(ctx, tx, p, a.Space, c.Source, v.CanManage) {
					continue
				}
				v.Available = s.collectible(ctx, tx, c) == nil
			} else if !v.CanManage || c.Source.Kind == "container" || c.Source.DeploymentID != "" {
				// A disabled or absent container provider cannot establish
				// visibility of the project and the full container ID.
				continue
			}
			switch {
			case !v.Enabled:
				v.CollectionState = "disabled"
			case err != nil:
				v.CollectionState = "unavailable"
			case !v.Available:
				v.CollectionState = "denied"
			case v.CollectionState == "":
				v.CollectionState = "pending"
			}
			if !v.Available {
				v.AttemptedAt, v.CollectedAt = 0, 0
			}
			v.CanFilter = s.Demand(ctx, tx, "logs.filter", sc) == nil
			v.CanExport = s.Demand(ctx, tx, "logs.export", sc) == nil
			out.Items = append(out.Items, v)
		}
		return nil
	})
	if err != nil {
		return api.LogSources{}, err
	}
	return out, nil
}

type change struct{ Before, After Collection }

func (s *Service) inspect(ctx context.Context, tx *sql.Tx, a access.Subject, v api.LogSource) (change, error) {
	d := change{After: Collection{Source: v, Actor: a}}
	bound := v.DeploymentID != "" || v.ProjectID != "" || v.DeploymentRevision != 0
	if (v.Follow || bound) && v.Kind != "container" && v.Kind != "journal" ||
		bound && (v.DeploymentID == "" || v.ProjectID == "" || v.DeploymentRevision <= 0) ||
		!domain.Valid(v) || v.RetentionDays > 0 && s.history == nil {
		return d, access.ErrInvalid
	}
	if v.ID == "" {
		if err := s.Check(ctx, tx, "logs.create"); err != nil {
			return d, err
		}
		if v.Revision != 0 {
			return d, access.ErrInvalid
		}
	} else {
		old, err := get(ctx, tx, a.Space, v.ID)
		if err != nil {
			return d, err
		}
		if err = s.Demand(ctx, tx, "logs.manage", contract.Scope(old.Source)); err != nil {
			return d, err
		}
		if old.Source.Revision != v.Revision {
			return d, access.ErrConflict
		}
		if v.Kind != old.Source.Kind || v.Target != old.Source.Target || v.Selector != old.Source.Selector ||
			old.Source.DeploymentID != "" && (v.DeploymentID != old.Source.DeploymentID || v.ProjectID != old.Source.ProjectID) ||
			!v.Enabled && (v.DeploymentID != old.Source.DeploymentID || v.ProjectID != old.Source.ProjectID || v.DeploymentRevision != old.Source.DeploymentRevision) {
			return d, access.ErrInvalid
		}
		d.Before = old
		// A manager must still be able to stop a stale collector after
		// its provider, credential or underlying resource was withdrawn.
		if old.Source.Enabled && !v.Enabled {
			return d, nil
		}
	}
	if v.Follow && v.Enabled && (!d.Before.Source.Follow || !d.Before.Source.Enabled) {
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM log_sources
WHERE json_extract(CAST(source AS TEXT),'$.follow')=1 AND json_extract(CAST(source AS TEXT),'$.enabled')=1 AND id<>?`, v.ID).Scan(&count); err != nil {
			return d, err
		}
		// Reserve sixteen of the existing 64 windows for on-demand viewers.
		if count >= 48 {
			return d, access.ErrLimit
		}
	}
	p, err := s.provider(ctx, tx, v.Kind)
	if err != nil {
		return d, err
	}
	// Check visibility before reporting duplicates, including for manually
	// entered task IDs. A missing target is indistinguishable from a hidden one.
	if !s.visible(ctx, tx, p, a.Space, v, false) {
		return d, access.ErrDenied
	}
	if v.Enabled {
		scope := contract.Scope(v)
		if v.ID == "" {
			// A new source needs a grant covering a fresh object ID.
			// Apply checks the actual ID again before inserting.
			scope.Object = rand.Text()
		}
		if err = s.Demand(ctx, tx, "logs.collect", scope); err != nil {
			return d, err
		}
	}
	// Registration still validates the provider's own target requirements,
	// including an SSH binding for a host. No reader is opened here.
	if v.ID == "" || v.Enabled {
		identity, err := p.Freeze(ctx, tx, a, v)
		if err != nil || identity == "" {
			return d, access.ErrDenied
		}
		if v.Enabled {
			d.After.Identity = identity
		}
	}
	// Seeing a service or run doesn't authorize a caller to discover who
	// already collects it. Only report a collision with a visible source.
	var existing string
	err = tx.QueryRowContext(ctx, "SELECT id FROM log_sources WHERE space_id=? AND kind=? AND target=? AND selector=? AND id<>?", a.Space, v.Kind, v.Target, v.Selector, v.ID).Scan(&existing)
	if err == nil {
		c, err := get(ctx, tx, a.Space, existing)
		if err != nil {
			return d, err
		}
		if s.Demand(ctx, tx, "logs.read", contract.Scope(c.Source)) != nil || !s.visible(ctx, tx, p, a.Space, c.Source, false) {
			return d, access.ErrDenied
		}
		return d, access.ErrConflict
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return d, err
	}
	return d, nil
}
func (s *Service) Review(ctx context.Context, in api.LogReview) (api.Ticket, error) {
	return s.Acknowledge(ctx, "logs.save", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.inspect(ctx, tx, a, in.Source)
	})
}
func (s *Service) Apply(ctx context.Context, in api.LogApply) (api.LogSource, error) {
	var out api.LogSource
	var space string
	err := s.Run(ctx, "logs.save", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		d, err := s.inspect(ctx, tx, a, in.Source)
		if err != nil {
			return err
		}
		if d.Before.Source.Enabled || d.After.Source.Enabled || in.Token != "" {
			if err = s.ConsumeImpact(ctx, tx, in.Token, "logs.save", d); err != nil {
				return err
			}
		}
		space = a.Space
		out = d.After.Source
		if out.ID == "" {
			out.ID = rand.Text()
		}
		out.Revision++
		if out.Enabled {
			if err = s.Demand(ctx, tx, "logs.collect", contract.Scope(out)); err != nil {
				return err
			}
		}
		raw, err := json.Marshal(out)
		if err != nil {
			return err
		}
		actor, err := json.Marshal(a)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO log_sources(space_id,id,revision,kind,target,selector,source,actor,identity) VALUES(?,?,?,?,?,?,?,?,?)
 ON CONFLICT(space_id,id) DO UPDATE SET revision=excluded.revision,source=excluded.source,actor=excluded.actor,identity=excluded.identity,attempted_at=0,collected_at=0,collection_state=''`, a.Space, out.ID, out.Revision, out.Kind, out.Target, out.Selector, raw, actor, d.After.Identity)
		if err != nil {
			return err
		}
		if d.Before.Source.RetentionDays > 0 {
			if err = resetHistory(ctx, tx, space, out.ID); err != nil {
				return err
			}
		}
		return s.Audit(ctx, tx, a, "logs.save", out.ID)
	})
	if err != nil {
		return api.LogSource{}, err
	}
	s.pool.invalidate(space, out.ID, out.Revision)
	return out, nil
}
