package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/search"
)

// ProjectNames is reused across the request's child providers. Inactive
// workspaces and projects outside the actor's read scope have no entry.
func (s *Service) ProjectNames(ctx context.Context, tx *sql.Tx, a access.Subject) (map[string]string, error) {
	allow, err := s.ScopeFilter(ctx, tx, "projects.read")
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT id,name FROM project_workspaces WHERE space_id=? AND retired=0", a.Space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		if allow(contract.Scope(id)) {
			out[id] = name
		}
	}
	return out, rows.Err()
}

// Environment names are readable under the same grant as the workspace
// detail. Neither effective settings nor descriptions participate.
func (s *Service) FindProjects(ctx context.Context, tx *sql.Tx, a access.Subject, into *search.Collector) error {
	allow, err := s.ScopeFilter(ctx, tx, "projects.read")
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT w.id,w.name,COALESCE(e.id,''),COALESCE(e.name,'')
 FROM project_workspaces w LEFT JOIN project_environments e ON e.space_id=w.space_id AND e.project_id=w.id
 WHERE w.space_id=? AND w.retired=0 ORDER BY w.id`, a.Space)
	if err != nil {
		return err
	}
	defer rows.Close()
	var prev string
	for rows.Next() {
		var id, name, env, label string
		if err := rows.Scan(&id, &name, &env, &label); err != nil {
			return err
		}
		if !allow(contract.Scope(id)) {
			continue
		}
		if id != prev {
			into.Add(api.ResourceHit{ID: id, Name: name, Kind: "project"}, "项目")
			prev = id
		}
		if env != "" {
			into.Add(api.ResourceHit{ID: env, Name: label, ParentID: id, Parent: name, Kind: "environment"}, "环境 项目")
		}
	}
	return rows.Err()
}
