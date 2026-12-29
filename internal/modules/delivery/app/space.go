package app

import (
	"context"
	"database/sql"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/delivery/protection"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func spaceIDs(rows *sql.Rows, err error) ([]string, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func DrainSpace(ctx context.Context, tx *sql.Tx, space string, now int64) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM delivery_plans WHERE space_id=?", space); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE delivery_receipts SET result='inactive' WHERE space_id=? AND result='queued'", space); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE delivery_protection_jobs SET status=CASE WHEN status='queued' THEN 'failed' ELSE 'review' END,
 finished_at=?,reason='interrupted' WHERE space_id=? AND status IN ('queued','running')`, now, space); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE delivery_external_cycles SET state='paused' WHERE state='waiting' AND job_id IN
 (SELECT id FROM delivery_external_jobs WHERE space_id=?)`, space); err != nil {
		return err
	}
	return stopDeployments(ctx, tx, space, now, false)
}

// A restored queue may predate a successful switch on the original timeline.
// Keep the original phase and physical reservation until a host observation
// resolves the operation, even when the saved phase precedes the first send.
func BeforeResume(ctx context.Context, tx *sql.Tx) error {
	now := time.Now().UnixMilli()
	if err := pauseRestoredSchedules(ctx, tx, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM delivery_plans"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE delivery_receipts SET result='inactive' WHERE result='queued'"); err != nil {
		return err
	}
	spaces, err := spaceIDs(tx.QueryContext(ctx, "SELECT DISTINCT space_id FROM delivery_deployments WHERE status='running'"))
	if err != nil {
		return err
	}
	for _, space := range spaces {
		if err := stopDeployments(ctx, tx, space, now, true); err != nil {
			return err
		}
	}
	return nil
}

func stopDeployments(ctx context.Context, tx *sql.Tx, space string, now int64, restored bool) error {
	ids, err := spaceIDs(tx.QueryContext(ctx, "SELECT id FROM delivery_deployments WHERE space_id=? AND status='running'", space))
	if err != nil {
		return err
	}
	for _, id := range ids {
		d, err := loadDispatch(ctx, tx, space, id)
		if err != nil {
			return err
		}
		switch {
		case restored:
			d.Status, d.Reason, d.Restored = "review", "restored", true
		case d.Phase == "queued" || d.Phase == "staged":
			// A live space drain still knows no remote write is in flight.
			d.Status, d.Phase, d.Reason = "failed", "blocked", "space_paused"
		default:
			d.Status, d.Reason = "review", "space_paused"
		}
		if err := writeDispatch(ctx, tx, &d, now); err != nil {
			return err
		}
	}
	return nil
}

// ResumeSpace moves overdue timers forward without performing a checkout,
// database operation or external call. Each owner rechecks access on use.
func ResumeSpace(ctx context.Context, tx *sql.Tx, space string, now int64) error {
	ids, err := spaceIDs(tx.QueryContext(ctx, "SELECT id FROM delivery_hooks WHERE space_id=? AND next_at BETWEEN 1 AND ?", space, now))
	if err != nil {
		return err
	}
	for _, id := range ids {
		h, err := loadHook(ctx, tx, id)
		if err != nil {
			return err
		}
		if h.Sources.Actor.Space != space || h.Config.Seconds <= 0 {
			return access.ErrConflict
		}
		next := time.UnixMilli(now).Add(time.Duration(h.Config.Seconds) * time.Second).UnixMilli()
		if _, err = tx.ExecContext(ctx, "UPDATE delivery_hooks SET next_at=? WHERE space_id=? AND id=?", next, space, id); err != nil {
			return err
		}
	}
	ids, err = spaceIDs(tx.QueryContext(ctx, `SELECT id FROM delivery_external_jobs WHERE space_id=? AND enabled=1 AND retired=0`, space))
	if err != nil {
		return err
	}
	for _, id := range ids {
		j, err := externalRecordByID(ctx, tx, id, "")
		if err != nil {
			return err
		}
		if j.space != space {
			return access.ErrConflict
		}
		next := j.NextDue
		if next <= now {
			next, err = externalNext(j.Cron, j.TimeZone, j.GraceMinutes, now)
			if err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE delivery_external_jobs SET next_due=?,wake_at=? WHERE space_id=? AND id=?`, next, next, space, id); err != nil {
			return err
		}
	}
	return resumeProtection(ctx, tx, space, time.UnixMilli(now))
}

func resumeProtection(ctx context.Context, tx *sql.Tx, space string, now time.Time) error {
	rows, err := tx.QueryContext(ctx, `SELECT project_id,service FROM delivery_protection WHERE space_id=? AND next_at BETWEEN 1 AND ?`, space, now.UnixMilli())
	if err != nil {
		return err
	}
	defer rows.Close()
	var keys []protectionScope
	for rows.Next() {
		k := protectionScope{Space: space}
		if err = rows.Scan(&k.Project, &k.Service); err != nil {
			return err
		}
		keys = append(keys, k)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, k := range keys {
		p, _, _, err := k.policy(ctx, tx)
		if err != nil {
			return err
		}
		next, ok := protection.Next(p.Config, now)
		if !ok {
			if _, err := tx.ExecContext(ctx, `UPDATE delivery_protection SET next_at=0,cleanup_at=0,stale=1 WHERE space_id=? AND project_id=? AND service=?`, space, k.Project, k.Service); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE delivery_protection SET next_at=? WHERE space_id=? AND project_id=? AND service=?`, next, space, k.Project, k.Service); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE delivery_protection SET cleanup_at=? WHERE space_id=? AND cleanup_at BETWEEN 1 AND ?`, now.Add(time.Hour).UnixMilli(), space, now.UnixMilli())
	return err
}
