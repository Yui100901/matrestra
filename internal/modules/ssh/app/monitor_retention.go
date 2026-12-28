package app

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/internal/platform/work"
)

func historyCutoff(now time.Time, days int) int64 {
	if days == 0 {
		return 0
	}
	return now.UTC().Truncate(time.Hour).Add(-time.Duration(days) * 24 * time.Hour).UnixMilli()
}

// Keep the existing per-server bound on a day's worth of readings, including
// manual sampling bursts. Older days expire separately even if sampling stops.
func trimMetricHistory(ctx context.Context, tx *sql.Tx, space, node string, at int64) error {
	policy, err := monitorPolicy(ctx, tx, space)
	if err != nil {
		return err
	}
	if policy.RetentionDays == 0 {
		_, err = tx.ExecContext(ctx, `DELETE FROM ssh_metric_samples WHERE seq IN (SELECT seq FROM ssh_metric_samples
 WHERE space_id=? AND node_id=? ORDER BY seq DESC LIMIT -1 OFFSET ?)`, space, node, historyLimit)
		return err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM ssh_metric_samples WHERE seq IN (SELECT seq FROM ssh_metric_samples
 WHERE space_id=? AND node_id=? AND observed_at>=? ORDER BY observed_at DESC,seq DESC LIMIT -1 OFFSET ?)`,
		space, node, at-24*time.Hour.Milliseconds(), historyLimit)
	return err
}

func (s *Service) registerHistoryCleanup(w *work.Worker) {
	w.Timers = append(w.Timers, work.Schedule{ID: "ssh.history_cleanup", Spec: work.Spec{Module: "ssh", Kind: "history_cleanup", Recovery: work.Retry},
		Every: time.Minute, Due: func(ctx context.Context, tx *sql.Tx, now time.Time) (bool, error) {
			var due bool
			stopped, err := s.Bus.ScheduleExclusions(ctx, tx)
			if err != nil {
				return false, err
			}
			err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ssh_monitor_policies
 WHERE instr(?, '|'||space_id||'|')=0 AND cleanup_at>0 AND cleanup_at<=?)`, stopped, now.UnixMilli()).Scan(&due)
			return due, err
		}})
	w.Handlers[work.Route{Module: "ssh", Name: "history_cleanup"}] = func(context.Context, work.Job) (work.Command, error) {
		return s.cleanupHistory, nil
	}
}

func (s *Service) cleanupHistory(ctx context.Context, tx *sql.Tx) error {
	now := s.Bus.Now()
	var space string
	var days int
	stopped, err := s.Bus.ScheduleExclusions(ctx, tx)
	if err != nil {
		return err
	}
	err = tx.QueryRowContext(ctx, `SELECT space_id,retention_days FROM ssh_monitor_policies WHERE retention_days>0 AND cleanup_at>0
 AND instr(?, '|'||space_id||'|')=0 AND cleanup_at<=? ORDER BY cleanup_at,space_id LIMIT 1`, stopped, now.UnixMilli()).Scan(&space, &days)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	const batch = 10000
	res, err := tx.ExecContext(ctx, `DELETE FROM ssh_metric_samples WHERE seq IN (SELECT seq FROM ssh_metric_samples
 WHERE space_id=? AND observed_at<? ORDER BY observed_at LIMIT ?)`, space, historyCutoff(now, days), batch)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	next := now.Truncate(time.Hour).Add(time.Hour)
	if n == batch {
		next = now
	}
	_, err = tx.ExecContext(ctx, "UPDATE ssh_monitor_policies SET cleanup_at=? WHERE space_id=?", next.UnixMilli(), space)
	return err
}
