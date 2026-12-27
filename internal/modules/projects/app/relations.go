package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Different capabilities may reference the same resource. The destination
// is the project's environment, not each capability binding.
func (s *Service) RelatedProjects(ctx context.Context, tx *sql.Tx, a access.Subject, r api.Resource) ([]api.CatalogRelation, error) {
	allow, err := s.ScopeFilter(ctx, tx, "projects.read")
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT p.id,p.name,e.id,e.name
 FROM project_references r JOIN project_workspaces p ON p.space_id=r.space_id AND p.id=r.project_id
 JOIN project_environments e ON e.space_id=p.space_id AND e.project_id=p.id AND e.id=r.environment
 WHERE r.space_id=? AND r.target=? AND p.retired=0 ORDER BY p.name,p.id,e.name,e.id`, a.Space, r.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.CatalogRelation
	for rows.Next() {
		row := api.CatalogRelation{Kind: "project"}
		if err := rows.Scan(&row.ID, &row.Name, &row.EnvironmentID, &row.Environment); err != nil {
			return nil, err
		}
		if allow(contract.Scope(row.ID)) {
			out = append(out, row)
		}
	}
	return out, rows.Err()
}
