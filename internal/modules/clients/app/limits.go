package app

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/scenes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

var ErrQuota = errors.New("grant quota exhausted")

// ChargeClient is called once by scenes between deduplication and reservation,
// after CheckClient validated this exact session in the same write transaction.
func (s *Service) ChargeClient(ctx context.Context, tx *sql.Tx, c contract.Client) error {
	g, err := load(ctx, tx, c.Space, c.AppID, c.GrantID)
	if err != nil {
		return err
	}
	now := s.Bus.Now()
	if c.Stamp != g.Stamp || g.Scope.MemberID != c.Subject || g.view(now.UnixMilli()).State != "active" {
		return access.ErrDenied
	}
	if g.Used >= g.Scope.Quota {
		return ErrQuota
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM client_charges WHERE admitted_at<=?`, now.Add(-time.Minute).UnixMilli()); err != nil {
		return err
	}
	var n int64
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM client_charges WHERE grant_id=?`, g.ID).Scan(&n); err != nil {
		return err
	}
	if n >= g.Scope.RatePerMinute {
		return access.ErrLimit
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO client_charges(grant_id,admitted_at) VALUES(?,?)`, g.ID, now.UnixMilli()); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE client_grants SET used=used+1 WHERE id=?`, g.ID)
	return err
}
