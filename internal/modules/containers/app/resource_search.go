package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/search"
)

// There is no background scan of remote hosts. Only durable container
// records with a project and an operation ID can be opened from a bookmark.
func (s *Service) FindContainers(ctx context.Context, tx *sql.Tx, a access.Subject, into *search.Collector) error {
	var grants []access.Filter
	for _, point := range []string{"containers.read", "delivery.read", "delivery.artifacts"} {
		allow, err := s.ScopeFilter(ctx, tx, point)
		if err != nil {
			return err
		}
		grants = append(grants, allow)
	}
	names, err := into.Parents("projects")
	if err != nil || len(names) == 0 {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT project_id,id,state,coalesce(json_extract(CAST(snapshot AS TEXT),'$.name'),''),
 coalesce(json_extract(CAST(snapshot AS TEXT),'$.containerId'),'')
 FROM containers_operations WHERE space_id=? AND state!='preview'
 AND json_extract(CAST(snapshot AS TEXT),'$.projectId')=project_id
 AND json_extract(CAST(snapshot AS TEXT),'$.id')=id
 AND json_extract(CAST(snapshot AS TEXT),'$.Binding.Actor.Space')=space_id`, a.Space)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var project, id, state, name, container string
		if err := rows.Scan(&project, &id, &state, &name, &container); err != nil {
			return err
		}
		label, ok := names[project]
		if !ok || name == "" && container == "" {
			continue
		}
		scope := projects.Scope(project)
		for _, allow := range grants {
			if !allow(scope) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		if name == "" {
			name = container
		}
		into.Add(api.ResourceHit{Kind: "container", ID: id, Name: name, ParentID: project, Parent: label, Status: state}, container, "容器")
	}
	return rows.Err()
}
