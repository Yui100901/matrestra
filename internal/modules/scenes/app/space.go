package app

import (
	"context"
	"database/sql"
)

// The persisted reason makes every future advance receipt-only, even when
// an operator resumes the space before the next clock tick.
func DrainSpace(ctx context.Context, tx *sql.Tx, space string, _ int64) error {
	rows, err := tx.QueryContext(ctx, "SELECT body FROM scene_invocations WHERE space_id=? AND state='running'", space)
	if err != nil {
		return err
	}
	var runs []invocation
	if err = each(rows, func(r invocation) { runs = append(runs, r) }); err != nil {
		return err
	}
	for i := range runs {
		if runs[i].View.Reason == "" {
			runs[i].View.Reason = "revoked"
		}
		if err = save(ctx, tx, &runs[i], 0); err != nil {
			return err
		}
	}
	return nil
}
