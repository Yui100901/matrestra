package app

import (
	"context"
	"database/sql"
)

// ArtifactReferenced is conservative. The opaque ID is a plain Base32
// substring in every serialized literal. Also protect prior versions,
// downstream input snapshots and a producing run until all dispatches end.
func (s *Service) ArtifactReferenced(ctx context.Context, tx *sql.Tx, space, id, producer string) (bool, error) {
	if err := s.Bus.Require(ctx, tx, "engine"); err != nil {
		return false, err
	}
	var found bool
	err := tx.QueryRowContext(ctx, `SELECT
 EXISTS(SELECT 1 FROM engine_graphs WHERE space_id=?1 AND instr(draft,?2)>0) OR
 EXISTS(SELECT 1 FROM engine_versions WHERE space_id=?1 AND instr(plan,?2)>0) OR
 EXISTS(SELECT 1 FROM engine_rules WHERE space_id=?1 AND instr(spec,?2)>0) OR
 EXISTS(SELECT 1 FROM engine_runs WHERE space_id=?1 AND ((id<>?3 AND instr(snapshot,?2)>0) OR (id=?3 AND status IN ('running','review'))))`, space, []byte(id), producer).Scan(&found)
	return found, err
}
