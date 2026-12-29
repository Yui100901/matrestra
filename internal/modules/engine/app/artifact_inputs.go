package app

import (
	"context"
	"database/sql"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Never use names from a mutable draft or a different project for search.
func (s *Service) ArtifactBuild(ctx context.Context, tx *sql.Tx, a access.Subject, project, run string) (api.ArtifactBuild, error) {
	var v api.ArtifactBuild
	var graph string
	if err := s.Bus.Require(ctx, tx, "engine"); err != nil {
		return v, err
	}
	err := tx.QueryRowContext(ctx, `SELECT r.id,r.graph_id,r.version,r.started_at,v.name
	 FROM engine_runs r JOIN engine_versions v ON r.space_id=v.space_id AND r.graph_id=v.graph_id AND r.version=v.version
	 JOIN engine_graphs g ON r.space_id=g.space_id AND r.graph_id=g.id
	 WHERE r.space_id=? AND r.id=? AND g.project_id=?`, a.Space, run, project).Scan(&v.RunID, &graph, &v.Version, &v.CreatedAt, &v.Name)
	if err != nil {
		return api.ArtifactBuild{}, checked(err)
	}
	if err = s.Background(ctx, tx, a, "engine.read", contract.Scope(graph)); err != nil {
		return api.ArtifactBuild{}, err
	}
	return v, nil
}

// A mapped value belongs to the actual producer run. Validate the entire
// set in the trigger transaction, before the first downstream task is queued.
func (s *Service) checkProducts(ctx context.Context, tx *sql.Tx, a access.Subject, plan api.GraphPlan, graph, entry string, values []api.GraphValue, parent string, bindings []api.ArtifactBinding) error {
	var project string
	loaded := false
	for _, n := range plan.Draft.Nodes {
		if n.ID != entry {
			continue
		}
		for _, p := range n.Parameters {
			mapped := slices.ContainsFunc(bindings, func(b api.ArtifactBinding) bool { return b.Parameter == p.Name })
			if !mapped && p.Product == nil {
				continue
			}
			idx := slices.IndexFunc(values, func(v api.GraphValue) bool { return v.Name == p.Name })
			if idx < 0 {
				continue
			}
			if !loaded {
				if err := tx.QueryRowContext(ctx, "SELECT project_id FROM engine_graphs WHERE space_id=? AND id=?", a.Space, graph).Scan(&project); err != nil {
					return checked(err)
				}
				loaded = true
			}
			// Standalone graphs can pass opaque values without delivery.
			if project == "" && p.Product == nil {
				continue
			}
			if project == "" || s.CheckArtifact == nil {
				return access.ErrDenied
			}
			producer := ""
			if mapped {
				producer = parent
			}
			if err := s.CheckArtifact(ctx, tx, a, api.ArtifactRef{ProjectID: project, ID: values[idx].Value}, producer, p.Product); err != nil {
				return err
			}
		}
	}
	return nil
}
