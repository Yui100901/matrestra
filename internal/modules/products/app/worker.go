package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/internal/modules/products/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// A scheduled release is a single durable command. Publication, revision,
// audit and worker receipt commit together even when resumed after restart.
func (s *Service) Register(w *work.Worker) {
	w.Handlers[publication] = func(_ context.Context, j work.Job) (work.Command, error) {
		return func(ctx context.Context, tx *sql.Tx) error {
			var raw []byte
			var product string
			var due int64
			err := tx.QueryRowContext(ctx, `SELECT product_id,publisher,scheduled_at FROM product_releases
 WHERE space_id=? AND id=? AND job=? AND state='scheduled'`, j.Space, j.Target, j.ID).Scan(&product, &raw, &due)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			} // canceled, rescheduled or published manually
			if err != nil {
				return err
			}
			p, err := Product(ctx, tx, j.Space, product)
			if err != nil {
				return err
			}
			now := s.Bus.Now().UnixMilli()
			if due > now {
				return access.ErrConflict
			}
			var a access.Subject
			if err := json.Unmarshal(raw, &a); err != nil {
				return err
			}
			if a.Space != j.Space || a.Member != j.Subject || a.Principal != j.Actor {
				return access.ErrDenied
			}
			err = s.Background(ctx, tx, a, "products.publish", contract.Scope(product))
			if err != nil && !errors.Is(err, access.ErrDenied) {
				return err
			}
			op, outcome := "products.publish", "ok"
			if err != nil || p.State != "active" {
				op, outcome = "products.cancel", "denied"
				err = changed(tx.ExecContext(ctx, `UPDATE product_releases SET state='draft',job=NULL,publisher=NULL,scheduled_at=0
 WHERE space_id=? AND id=? AND job=?`, j.Space, j.Target, j.ID))
			} else {
				err = publish(ctx, tx, j.Space, product, j.Target, now)
			}
			if err != nil {
				return err
			}
			if err := saveProduct(ctx, tx, j.Space, p); err != nil {
				return err
			}
			return s.Bus.Audit(ctx, tx, j.Trace, op, outcome)
		}, nil
	}
}
