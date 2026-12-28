package work

import (
	"context"
	"database/sql"
)

// JobChecked requires evidence for the exact job, not a sibling attempt
// carrying the same run target, actor or cause.
func JobChecked(ctx context.Context, tx *sql.Tx, t Trace, r Route, id string) (bool, error) {
	var checked bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM jobs j JOIN audit_records a
 ON a.space_id=j.space_id AND a.target=j.id AND a.cause=j.cause
 WHERE j.space_id=? AND j.module=? AND j.kind=? AND j.actor=? AND j.subject=? AND j.target=? AND j.cause=? AND j.id=? AND j.state='done'
 AND a.actor='local' AND a.subject='operator' AND a.action='reconcile.job.checked' AND a.outcome='ok')`,
		t.Space, r.Module, r.Name, t.Actor, t.Subject, t.Target, t.Cause, id).Scan(&checked)
	return checked, err
}

// RequestJobCheck also covers older records where the coordinator itself
// finished while its provider's actual result was still unknown.
func RequestJobCheck(ctx context.Context, tx *sql.Tx, t Trace, r Route, id string) error {
	if checked, err := JobChecked(ctx, tx, t, r, id); err != nil || checked {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE jobs SET state='verify',stopped=1 WHERE space_id=? AND module=? AND kind=?
 AND actor=? AND subject=? AND target=? AND cause=? AND id=? AND state IN ('done','failed','review')`,
		t.Space, r.Module, r.Name, t.Actor, t.Subject, t.Target, t.Cause, id)
	return err
}

// A coordinator cannot be closed while another step still holds a lease,
// is queued, or awaits an independent check.
func JobsSettled(ctx context.Context, tx *sql.Tx, t Trace, r Route) (bool, error) {
	var settled bool
	err := tx.QueryRowContext(ctx, `SELECT NOT EXISTS(SELECT 1 FROM jobs WHERE space_id=? AND module=? AND kind=? AND target=?
 AND state IN ('queued','leased','review','verify'))`, t.Space, r.Module, r.Name, t.Target).Scan(&settled)
	return settled, err
}
