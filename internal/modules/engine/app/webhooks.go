package app

import (
	"context"
	"database/sql"
	"slices"

	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// CheckWebhook validates a configured binding before a provider accepts a
// delivery. Webhook repeats admission in the transaction that starts the run.
func (s *Service) CheckWebhook(ctx context.Context, tx *sql.Tx, a access.Subject, signal contract.Signal) error {
	r, err := readRule(ctx, tx, a.Space, signal.Rule.ID)
	if err != nil {
		return err
	}
	if !r.Enabled || r.actor != a || r.Spec.Source != "WEBHOOK" || r.Spec.Issuer != signal.Issuer || r.Revision != signal.Rule.Revision || a.Space != signal.Space {
		return access.ErrDenied
	}
	p, err := s.validateRule(ctx, tx, a, r.Spec)
	if err != nil {
		return err
	}
	if _, err = domain.Entry(p, r.Spec.Entry, "WEBHOOK", append(slices.Clone(r.Spec.Inputs), signal.Inputs...)); err != nil {
		return access.ErrInvalid
	}
	return nil
}
func (s *Service) RunStatus(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (string, error) {
	var graph, status string
	err := tx.QueryRowContext(ctx, "SELECT graph_id,status FROM engine_runs WHERE space_id=? AND id=?", a.Space, id).Scan(&graph, &status)
	if err != nil {
		return "", err
	}
	if err = s.Background(ctx, tx, a, "engine.read", contract.Scope(graph)); err != nil {
		return "", err
	}
	return status, nil
}
