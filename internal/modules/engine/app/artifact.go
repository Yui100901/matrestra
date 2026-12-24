package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// GuardArtifact prevents a downstream deployment from substituting a
// sibling artifact, even via a literal in a different step of the graph.
func (s *Service) GuardArtifact(ctx context.Context, tx *sql.Tx, t contract.Task, id string) error {
	if t.Run.Source != "UPSTREAM" {
		return nil
	}
	var ruleID string
	err := tx.QueryRowContext(ctx, "SELECT rule_id FROM engine_triggers WHERE space_id=? AND run_id=? AND reason='started'", t.Actor.Space, t.Run.ID).Scan(&ruleID)
	if err != nil {
		return checked(err)
	}
	r, err := readRule(ctx, tx, t.Actor.Space, ruleID)
	if err != nil {
		return err
	}
	if r.Spec.Artifact == nil || !r.Enabled {
		return access.ErrDenied
	}
	previous, err := load(ctx, tx, t.Actor.Space, t.Run.Parent)
	if err != nil {
		return err
	}
	v, ok := previous.State.Artifact(*r.Spec.Artifact)
	if !ok || v.Value != id || previous.Status != "success" || previous.GraphID != r.Spec.Upstream.ID || previous.Version != r.Spec.Upstream.Version {
		return access.ErrDenied
	}
	return nil
}
