// Package app stores drafts and publishes versioned plans. Provider status is
// resolved in the caller's transaction, independently for every operation.
package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type Service struct {
	CheckServiceStart       func(context.Context, *sql.Tx, access.Subject, api.GraphRef, api.GraphServiceStart) error
	NotifyAttempt           func(context.Context, *sql.Tx, string, string, string, string) error
	CheckFanout             func(context.Context, *sql.Tx, access.Subject, api.FanoutSpec, api.GraphRef) (string, error)
	ArtifactSource          func(context.Context, *sql.Tx, access.Subject, api.ArtifactRef) (contract.ArtifactSource, error)
	CheckEnvironmentSources func(context.Context, *sql.Tx, access.Subject, string, []api.GraphEnvironmentSource) error
	access.Runtime
	CheckArtifact  func(context.Context, *sql.Tx, access.Subject, api.ArtifactRef, string, *api.BuildProduct) error
	CheckProject   func(context.Context, *sql.Tx, access.Subject, string, bool) error
	CheckPinned    func(context.Context, *sql.Tx, access.Subject, contract.Pinned) error
	Automation     func(context.Context, *sql.Tx, access.Subject, api.ProjectUse) error
	ResolveSetting func(context.Context, *sql.Tx, access.Subject, api.SettingRef) (api.Setting, error)
	registry       *domain.Registry
	handlers       map[versionKey]Adapter
}

func New(rt access.Runtime, providers ...api.StepSpec) (*Service, error) {
	registry, err := domain.NewRegistry(providers...)
	if err != nil {
		return nil, err
	}
	return &Service{Runtime: rt, registry: registry}, nil
}

func (s *Service) current(ctx context.Context, tx *sql.Tx) (*domain.Registry, error) {
	active := map[string]bool{}
	enabled := func(id string) (bool, error) {
		if ok, checked := active[id]; checked {
			return ok, nil
		}
		err := s.Bus.Require(ctx, tx, id)
		if err != nil && !errors.Is(err, work.ErrUnavailable) {
			return false, err
		}
		active[id] = err == nil
		return active[id], nil
	}
	var providers []api.StepSpec
	for _, spec := range s.registry.Catalog() {
		if spec.Provider == "engine" {
			continue
		}
		ok, err := enabled(spec.Provider)
		if err != nil {
			return nil, err
		}
		// A step can require a second data provider even if its primary
		// module also works independently. Hide it from both plans and UI.
		if extra, has := s.handlers[versionKey{spec.Type, spec.Version}].(interface{ Dependencies() []string }); has && ok {
			for _, id := range extra.Dependencies() {
				if ok, err = enabled(id); err != nil {
					return nil, err
				}
				if !ok {
					break
				}
			}
		}
		if ok {
			providers = append(providers, spec)
		}
	}
	return domain.NewRegistry(providers...)
}

func (s *Service) Catalog(ctx context.Context) ([]api.StepSpec, error) {
	var out []api.StepSpec
	err := s.LocalRead(ctx, "engine.steps", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Check(ctx, tx, "engine.create"); err != nil {
			if !errors.Is(err, access.ErrDenied) {
				return err
			}
			if _, err := s.ScopeFilter(ctx, tx, "engine.read"); err != nil {
				return err
			}
		}
		r, err := s.current(ctx, tx)
		if err == nil {
			out = r.Catalog()
		}
		return err
	})
	return out, err
}

func summaries(ctx context.Context, tx *sql.Tx, space string, visit func(api.GraphSummary)) error {
	rows, err := tx.QueryContext(ctx, "SELECT id,name,revision,latest FROM engine_graphs WHERE space_id=? ORDER BY name,id", space)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var item api.GraphSummary
		if err := rows.Scan(&item.ID, &item.Name, &item.Revision, &item.Latest); err != nil {
			return err
		}
		visit(item)
	}
	return rows.Err()
}

func Targets(ctx context.Context, tx *sql.Tx, space string) ([]module.Target, error) {
	out := []module.Target{}
	err := summaries(ctx, tx, space, func(v api.GraphSummary) {
		out = append(out, module.Target{Space: space, DisplayName: v.Name, Object: api.Object{ID: v.ID, Revision: v.Revision, Scope: contract.Scope(v.ID)}})
	})
	return out, err
}

func (s *Service) List(ctx context.Context) ([]api.GraphSummary, error) {
	out := []api.GraphSummary{}
	err := s.LocalRead(ctx, "engine.list", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := s.ScopeFilter(ctx, tx, "engine.read")
		if err != nil {
			return err
		}
		// Use the same ordering and visibility as History. The engine_history
		// index finds the latest run without fetching drafts or run snapshots.
		rows, err := tx.QueryContext(ctx, `SELECT g.id,g.name,g.revision,g.latest,g.project_id,COALESCE(v.revision,0),
 COALESCE(r.id,''),COALESCE(r.version,0),COALESCE(r.status,''),COALESCE(r.started_at,0)
 FROM engine_graphs g LEFT JOIN engine_versions v
 ON v.space_id=g.space_id AND v.graph_id=g.id AND v.version=g.latest
 LEFT JOIN engine_runs r ON r.rowid=(
   SELECT rowid FROM engine_runs WHERE space_id=g.space_id AND graph_id=g.id
   ORDER BY started_at DESC,rowid DESC LIMIT 1)
 WHERE g.space_id=? ORDER BY g.name,g.id`, a.Space)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v api.GraphSummary
			var recent api.GraphActivity
			if err := rows.Scan(&v.ID, &v.Name, &v.Revision, &v.Latest, &v.ProjectID, &v.PublishedRevision,
				&recent.ID, &recent.Version, &recent.Status, &recent.StartedAt); err != nil {
				return err
			}
			if !allow(contract.Scope(v.ID)) {
				continue
			}
			if recent.ID != "" {
				v.Recent = &recent
			}
			out = append(out, v)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		// A project can be retired, disabled or outside this graph reader's scope.
		visible := map[string]bool{"": false}
		for i, graph := range out {
			if _, seen := visible[graph.ProjectID]; !seen {
				visible[graph.ProjectID] = s.CheckProject != nil && s.CheckProject(ctx, tx, a, graph.ProjectID, false) == nil
			}
			if !visible[graph.ProjectID] {
				out[i].ProjectID = ""
			}
		}
		return nil
	})
	return out, err
}

func checked(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return access.ErrDenied
	}
	return err
}

// CheckProjectScope limits delivery steps to the graph's originating project.
// Unassigned graphs predate this directory and may refer to different projects.
// The caller must still authorize the actor, task and referenced resource.
func (s *Service) CheckProjectScope(ctx context.Context, tx *sql.Tx, space, graph, project string) error {
	var assigned string
	err := tx.QueryRowContext(ctx, "SELECT project_id FROM engine_graphs WHERE space_id=? AND id=?", space, graph).Scan(&assigned)
	if err != nil {
		return checked(err)
	}
	if project == "" || assigned != "" && assigned != project {
		return access.ErrDenied
	}
	return nil
}

func draft(ctx context.Context, tx *sql.Tx, space, id string) (api.GraphRecord, error) {
	var d api.GraphRecord
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT id,name,revision,latest,draft FROM engine_graphs WHERE space_id=? AND id=?", space, id).Scan(&d.ID, &d.Name, &d.Revision, &d.Latest, &raw)
	if err != nil {
		return d, checked(err)
	}
	err = json.Unmarshal(raw, &d.Draft)
	return d, err
}

func (s *Service) Detail(ctx context.Context, in api.GraphRef) (api.GraphRecord, error) {
	var d api.GraphRecord
	err := s.LocalRead(ctx, "engine.detail", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Demand(ctx, tx, "engine.read", contract.Scope(in.ID)); err != nil {
			return err
		}
		var err error
		d, err = draft(ctx, tx, a.Space, in.ID)
		if err != nil {
			return err
		}
		var project string
		if err = tx.QueryRowContext(ctx, "SELECT project_id FROM engine_graphs WHERE space_id=? AND id=?", a.Space, in.ID).Scan(&project); err != nil {
			return err
		}
		if project != "" && s.CheckProject != nil && s.CheckProject(ctx, tx, a, project, false) == nil {
			d.ProjectID = project
		}
		d.Actions = []string{}
		for _, point := range []string{"engine.edit", "engine.publish", "engine.run", "engine.rules", "engine.invoke"} {
			if err := s.Demand(ctx, tx, point, contract.Scope(d.ID)); err == nil {
				d.Actions = append(d.Actions, point)
				if point == "engine.edit" {
					d.CanRestore = d.Latest > 0 && project == d.ProjectID
					previous, err := replacedDraft(ctx, tx, a.Space, d.GraphSummary)
					if err != nil {
						return err
					}
					d.Replaced = previous
				}
			} else if !errors.Is(err, access.ErrDenied) {
				return err
			}
		}
		d.Versions = []api.GraphVersion{}
		rows, err := tx.QueryContext(ctx, `SELECT version,name,revision,digest,author,published_at FROM engine_versions
   WHERE space_id=? AND graph_id=? ORDER BY version DESC`, a.Space, in.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v api.GraphVersion
			if err := rows.Scan(&v.Version, &v.Name, &v.Revision, &v.Digest, &v.Author, &v.PublishedAt); err != nil {
				return err
			}
			d.Versions = append(d.Versions, v)
		}
		return rows.Err()
	})
	return d, err
}

func (s *Service) version(ctx context.Context, tx *sql.Tx, space string, in api.GraphRef) (api.PublishedGraph, error) {
	var p api.PublishedGraph
	v := &p.Release
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT version,name,revision,digest,author,published_at,plan FROM engine_versions
  WHERE space_id=? AND graph_id=? AND version=?`, space, in.ID, in.Version).Scan(&v.Version, &v.Name, &v.Revision, &v.Digest, &v.Author, &v.PublishedAt, &raw)
	if err != nil {
		return p, checked(err)
	}
	if err := json.Unmarshal(raw, &p.Plan); err != nil {
		return p, err
	}
	r, err := s.current(ctx, tx)
	if err != nil {
		return p, err
	}
	p.Available = p.Plan.Digest == v.Digest && r.Available(p.Plan)
	return p, nil
}

func (s *Service) Version(ctx context.Context, in api.GraphRef) (api.PublishedGraph, error) {
	var p api.PublishedGraph
	err := s.LocalRead(ctx, "engine.version", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Demand(ctx, tx, "engine.read", contract.Scope(in.ID)); err != nil {
			return err
		}
		var err error
		p, err = s.version(ctx, tx, a.Space, in)
		return err
	})
	return p, err
}
