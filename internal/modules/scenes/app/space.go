package app

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/internal/platform/work"
)

// A graph may already have committed its result while the scene is still
// computing. The original coordinator could have sent the reserved commands
// since the snapshot. Never advance that tree or declare its targets unsent.
func BeforeResume(ctx context.Context, tx *sql.Tx) error {
	// Audit uses the caller's resume transaction and only needs a clock.
	audit := work.Bus{Now: time.Now}
	// save removes each invocation from the scene_due index range.
	for {
		var space, id string
		err := tx.QueryRowContext(ctx, "SELECT space_id,id FROM scene_invocations WHERE state='running' ORDER BY due_at,seq LIMIT 1").Scan(&space, &id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		r, err := loadRun(ctx, tx, space, id)
		if err != nil {
			return err
		}
		v := &r.View
		v.State, v.FinishedAt = "unknown", max(v.AcceptedAt, audit.Now().UnixMilli())
		if v.Reason == "" {
			v.Reason = "restored"
		}
		for j := range v.Calls {
			c := &v.Calls[j]
			r.Steps[j].Inputs = ""
			if unresolved(c.State) {
				c.State = "unknown"
				if c.Reason == "" {
					c.Reason = "restored"
				}
			}
			for k := range c.Targets {
				t := &c.Targets[k]
				if unresolved(t.State) {
					t.State, t.Reason = "unknown", "restored"
				}
			}
		}
		if err := save(ctx, tx, &r, 0); err != nil {
			return err
		}
		if err := audit.Audit(ctx, tx, r.trace(v.ID), "scenes.unknown", "unknown"); err != nil {
			return err
		}
	}
}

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
