package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// ArtifactVariableRuns resolves immutable source membership, never today's
// draft, variable values, a different entry, or an unrelated project.
func (s *Service) ArtifactVariableRuns(ctx context.Context, tx *sql.Tx, a access.Subject, project, set string) ([]string, error) {
	if err := s.Bus.Require(ctx, tx, "engine"); err != nil {
		return nil, err
	}
	if s.CheckProject == nil || project == "" || set == "" {
		return nil, access.ErrDenied
	}
	if err := s.CheckProject(ctx, tx, a, project, false); err != nil {
		return nil, err
	}
	allow, err := s.ScopeFilter(ctx, tx, "engine.read")
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT r.graph_id,r.entry,v.plan,json_group_array(r.id)
 FROM engine_runs r JOIN engine_versions v ON v.space_id=r.space_id AND v.graph_id=r.graph_id AND v.version=r.version
 JOIN engine_graphs g ON g.space_id=r.space_id AND g.id=r.graph_id
 WHERE r.space_id=? AND g.project_id=? GROUP BY r.graph_id,r.version,r.entry`, a.Space, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	runs := []string{}
	for rows.Next() {
		var id, entry string
		var raw, ids []byte
		if err = rows.Scan(&id, &entry, &raw, &ids); err != nil {
			return nil, err
		}
		if !allow(contract.Scope(id)) {
			continue
		}
		var plan api.GraphPlan
		if err = json.Unmarshal(raw, &plan); err != nil {
			return nil, err
		}
		for _, n := range plan.Draft.Nodes {
			if n.Type != "engine.start" || n.ID != entry {
				continue
			}
			match := false
			for _, layer := range n.Environment {
				if layer.Kind == "set" && layer.SetID == set {
					match = true
					break
				}
			}
			for _, p := range n.Parameters {
				if match || s.ResolveSetting == nil {
					break
				}
				if p.Setting == nil {
					continue
				}
				ref, err := s.ResolveSetting(ctx, tx, a, *p.Setting)
				if errors.Is(err, access.ErrDenied) || errors.Is(err, access.ErrConflict) {
					continue
				}
				if err != nil {
					return nil, err
				}
				match = ref.ProjectID == project && ref.SetID == set && ref.Name == p.Name
			}
			if match {
				var values []string
				if err = json.Unmarshal(ids, &values); err != nil {
					return nil, err
				}
				runs = append(runs, values...)
			}
			break
		}
	}
	return runs, rows.Err()
}
