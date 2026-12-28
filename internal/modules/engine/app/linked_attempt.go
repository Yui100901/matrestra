package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// LinkedAttempt is a read-only handoff to the existing run inspector. It is
// stricter than the execution gate, which also accepts older unscoped graphs.
// Use the exact project, job and run and the same input checks as Progress.
func (s *Service) LinkedAttempt(ctx context.Context, tx *sql.Tx, a access.Subject, project, run, operation string) (api.GraphRef, error) {
	var ref api.GraphRef
	if project == "" || run == "" || operation == "" || s.Bus.Require(ctx, tx, "engine") != nil {
		return ref, access.ErrDenied
	}
	var entry string
	err := tx.QueryRowContext(ctx, `SELECT r.graph_id,r.version,r.entry FROM engine_runs r
 JOIN engine_graphs g ON g.space_id=r.space_id AND g.id=r.graph_id
 WHERE r.space_id=? AND g.project_id=? AND r.id=? AND EXISTS (
 SELECT 1 FROM engine_attempts e WHERE e.space_id=r.space_id AND e.run_id=r.id AND e.job=?)`,
		a.Space, project, run, operation).Scan(&ref.ID, &ref.Version, &entry)
	if err != nil {
		return api.GraphRef{}, checked(err)
	}
	if err := s.Demand(ctx, tx, "engine.read", contract.Scope(ref.ID)); err != nil {
		return api.GraphRef{}, err
	}
	version, err := s.version(ctx, tx, a.Space, ref)
	if err != nil {
		return api.GraphRef{}, err
	}
	if _, err := s.settings(ctx, tx, a, version.Plan.Draft, entry); err != nil {
		return api.GraphRef{}, err
	}
	return ref, nil
}
