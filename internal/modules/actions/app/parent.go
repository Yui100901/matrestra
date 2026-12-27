package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/internal/modules/actions/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

// Available includes deliveries awaiting an operator finding. A parent must
// not create a new intent while the previous physical effect is uncertain.
func (s *Service) Available(ctx context.Context, tx *sql.Tx, space, node string) (bool, error) {
	var busy bool
	err := store.Repeated(tx).QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM action_targets WHERE space_id=? AND node_id=? AND
 (state IN ('queued','sent','received') OR (state='unknown' AND finding='')))`, space, node).Scan(&busy)
	return !busy, err
}

// Retryable only permits the latest, explicitly failed attempt for a
// normal-risk capability whose immutable schema declares a safe retry.
func (s *Service) Retryable(ctx context.Context, tx *sql.Tx, space, id string, origin contract.Origin) (bool, error) {
	o, err := s.lookup(ctx, tx, space, id)
	if err != nil {
		return false, err
	}
	if o.Origin != origin || origin.Parent == "" {
		return false, access.ErrDenied
	}
	if o.View.State != "failed" || o.View.SentAt == 0 || o.Plan.Spec.Risk != "normal" || !o.Plan.Spec.RetrySafe {
		return false, nil
	}
	var latest string
	err = tx.QueryRowContext(ctx, `SELECT t.operation_id FROM action_targets t JOIN action_operations o ON o.id=t.operation_id
 WHERE t.space_id=? AND t.node_id=? ORDER BY o.seq DESC LIMIT 1`, space, o.Plan.View.Intent.NodeID).Scan(&latest)
	if errors.Is(err, sql.ErrNoRows) {
		return false, access.ErrConflict
	}
	return latest == id, err
}

// Withdraw only stops the parent's own unissued command. A sent or received
// attempt retains its deadline and can still settle after a parent stops.
func (s *Service) Withdraw(ctx context.Context, tx *sql.Tx, space, id string, origin contract.Origin) error {
	o, err := s.lookup(ctx, tx, space, id)
	if err != nil {
		return err
	}
	if o.Origin != origin || origin.Parent == "" {
		return access.ErrDenied
	}
	if o.View.State == "queued" {
		return s.stop(ctx, tx, o, "cancelled", "parent")
	}
	return nil
}
