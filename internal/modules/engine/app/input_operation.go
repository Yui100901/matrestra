package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// InputOperation finds the successful operation that supplied a bound input.
// The current published plan, resolved values and current iteration must all
// agree. A literal equal to a previous output has no source operation.
func (s *Service) InputOperation(ctx context.Context, tx *sql.Tx, t contract.Task, input, output string) (string, error) {
	x, err := load(ctx, tx, t.Actor.Space, t.Job.Target)
	if err != nil {
		return "", err
	}
	if x.Status != "running" || x.ID != t.Run.ID || x.GraphID != t.Run.GraphID || x.Version != t.Run.Version || x.ActorRecord != t.Actor {
		return "", access.ErrDenied
	}
	plan, err := s.activePlan(ctx, tx, t.Actor.Space, api.GraphRef{ID: x.GraphID, Version: x.Version})
	if err != nil {
		return "", err
	}
	for _, n := range plan.Draft.Nodes {
		if n.ID != t.Step {
			continue
		}
		for _, b := range n.Inputs {
			if b.Name != input || b.Port != output || b.From == "" || b.Value != nil {
				continue
			}
			source := x.State.Step(b.From)
			if source == nil || source.Status != "success" {
				return "", access.ErrDenied
			}
			match := false
			for _, v := range source.Outputs {
				if v.Name != output || v.Value == "" {
					continue
				}
				for _, in := range t.Inputs {
					if in.Name == input && in.Value == v.Value {
						match = true
					}
				}
			}
			if !match {
				return "", access.ErrDenied
			}
			var job string
			err = tx.QueryRowContext(ctx, "SELECT job FROM engine_attempts WHERE space_id=? AND run_id=? AND node=? AND iteration=? AND status='success' ORDER BY rowid DESC LIMIT 1", t.Actor.Space, x.ID, b.From, source.Iteration).Scan(&job)
			if err == sql.ErrNoRows {
				return "", access.ErrDenied
			}
			return job, err
		}
	}
	return "", access.ErrDenied
}
