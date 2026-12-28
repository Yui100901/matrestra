package app

import (
	"context"
	"database/sql"
	"slices"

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
	var revision int64
	err := tx.QueryRowContext(ctx, "SELECT rule_id,revision FROM engine_triggers WHERE space_id=? AND run_id=? AND reason='started'", t.Actor.Space, t.Run.ID).Scan(&ruleID, &revision)
	if err != nil {
		return checked(err)
	}
	r, err := readRule(ctx, tx, t.Actor.Space, ruleID)
	if err != nil {
		return err
	}
	if !r.Enabled || r.Revision != revision || r.Spec.GraphID != t.Run.GraphID || r.Spec.Version != t.Run.Version || r.Spec.Entry != t.Run.Entry {
		return access.ErrDenied
	}
	previous, err := load(ctx, tx, t.Actor.Space, t.Run.Parent)
	if err != nil {
		return err
	}
	values, ok := previous.State.MappedArtifacts(r.Spec)
	if !ok || previous.Status != "success" || previous.GraphID != r.Spec.Upstream.ID || previous.Version != r.Spec.Upstream.Version {
		return access.ErrDenied
	}
	found := false
	for _, v := range values {
		if !slices.Contains(t.Parameters, v) {
			return access.ErrDenied
		}
		found = found || v.Value == id
	}
	if !found {
		return access.ErrDenied
	}
	return nil
}
