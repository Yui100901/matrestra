package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func (s *Service) RegisterMetrics(w *work.Worker) {
	s.registerHistoryCleanup(w)
	s.registerGroupSchedule(w)
	w.Timers = append(w.Timers, work.Schedule{ID: "ssh.metrics_tick", Spec: work.Spec{Module: "ssh", Kind: "metrics_tick", Recovery: work.Retry}, Every: 5 * time.Second, Due: func(ctx context.Context, tx *sql.Tx, now time.Time) (bool, error) {
		var due bool
		stopped, maskErr := s.Bus.ScheduleExclusions(ctx, tx)
		if maskErr != nil {
			return false, maskErr
		}
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ssh_metric_policies p WHERE instr(?, '|'||space_id||'|')=0 AND next_at>0 AND next_at<=?
 AND NOT EXISTS(SELECT 1 FROM ssh_monitor_policies m WHERE m.space_id=p.space_id AND m.enabled=0))`, stopped, now.UnixMilli()).Scan(&due)
		return due, err
	}})
	w.Handlers[work.Route{Module: "ssh", Name: "metrics_tick"}] = func(context.Context, work.Job) (work.Command, error) { return s.metricsSweep, nil }
	w.Handlers[work.Route{Module: "ssh", Name: "metrics_collect"}] = s.collectScheduled
	w.Parallelism = max(w.Parallelism, 3)
}

func (s *Service) metricsSweep(ctx context.Context, tx *sql.Tx) error {
	now := s.Bus.Now()
	stopped, maskErr := s.Bus.ScheduleExclusions(ctx, tx)
	if maskErr != nil {
		return maskErr
	}
	rows, err := tx.QueryContext(ctx, `SELECT space_id,node_id,actor FROM ssh_metric_policies p WHERE instr(?, '|'||space_id||'|')=0 AND next_at>0 AND next_at<=?
 AND NOT EXISTS(SELECT 1 FROM ssh_monitor_policies m WHERE m.space_id=p.space_id AND m.enabled=0) ORDER BY next_at,node_id LIMIT 32`, stopped, now.UnixMilli())
	if err != nil {
		return err
	}
	type due struct {
		space, id string
		actor     access.Subject
	}
	var dueList []due
	for rows.Next() {
		var item due
		var raw []byte
		if err := rows.Scan(&item.space, &item.id, &raw); err != nil {
			rows.Close()
			return err
		}
		if err := json.Unmarshal(raw, &item.actor); err != nil {
			rows.Close()
			return err
		}
		dueList = append(dueList, item)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, item := range dueList {
		if item.space != item.actor.Space {
			return access.ErrConflict
		}
		id, err := s.Bus.Enqueue(ctx, tx, item.actor.Trace(item.id), work.Spec{Module: "ssh", Kind: "metrics_collect", Recovery: work.Retry}, now)
		if errors.Is(err, work.ErrFull) {
			break
		}
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE ssh_metric_policies SET job=?,next_at=? WHERE space_id=? AND node_id=?`, id, now.Add(2*time.Minute).UnixMilli(), item.space, item.id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) checkMetricJob(ctx context.Context, tx *sql.Tx, j work.Job, a access.Subject) error {
	if err := s.Bus.CheckLease(ctx, tx, j); err != nil {
		return err
	}
	if a.Space != j.Space || a.Member != j.Subject || a.Principal != j.Actor {
		return access.ErrDenied
	}
	var active bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ssh_metric_policies WHERE space_id=? AND node_id=? AND job=?)`, j.Space, j.Target, j.ID).Scan(&active); err != nil {
		return err
	}
	if !active {
		return access.ErrConflict
	}
	if err := s.Background(ctx, tx, a, "ssh.manage", nodes.Scope(api.Node{Kind: "server", ID: j.Target})); err != nil {
		return err
	}
	return s.BackgroundSpace(ctx, tx, a, "vault.use")
}

func metricBlocked(err error) bool {
	return errors.Is(err, access.ErrDenied) || errors.Is(err, access.ErrConflict) || errors.Is(err, work.ErrUnavailable) || errors.Is(err, sql.ErrNoRows)
}

func (s *Service) collectScheduled(ctx context.Context, j work.Job) (work.Command, error) {
	var task attempt
	var out api.SSHCollection
	var cfg api.SSHMetricsSettings
	var a access.Subject
	release := func(ctx context.Context, tx *sql.Tx, next int64) error {
		_, err := tx.ExecContext(ctx, `UPDATE ssh_metric_policies SET job='',next_at=? WHERE space_id=? AND node_id=? AND job=?`, next, j.Space, j.Target, j.ID)
		return err
	}
	stop := func(ctx context.Context, tx *sql.Tx) error { return release(ctx, tx, 0) }
	err := s.Bus.Admit(ctx, j, func(ctx context.Context, tx *sql.Tx) error {
		var raw, actor []byte
		if err := tx.QueryRowContext(ctx, "SELECT config,actor FROM ssh_metric_policies WHERE space_id=? AND node_id=? AND job=?", j.Space, j.Target, j.ID).Scan(&raw, &actor); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return err
		}
		if err := json.Unmarshal(actor, &a); err != nil {
			return err
		}
		if !cfg.Enabled || !validMetrics(cfg) || cfg.Target.NodeID != j.Target {
			return access.ErrConflict
		}
		if err := s.checkMetricJob(ctx, tx, j, a); err != nil {
			return err
		}
		task.job = &j
		return s.beginSample(ctx, tx, a, cfg.Target, &task, &out)
	})
	if errors.Is(err, access.ErrLimit) {
		return func(ctx context.Context, tx *sql.Tx) error {
			return release(ctx, tx, s.Bus.Now().Add(5*time.Second).UnixMilli())
		}, nil
	}
	if metricBlocked(err) {
		return stop, nil
	}
	if err != nil {
		return nil, err
	}
	var sample *api.SSHServerSample
	if task.trace.Cause != "" {
		sample, out.Status, err = s.sample(ctx, &task)
		if err != nil {
			if metricBlocked(err) {
				return stop, nil
			}
			return nil, err
		}
	}
	return func(ctx context.Context, tx *sql.Tx) error {
		if err := s.checkMetricJob(ctx, tx, j, a); err != nil {
			if metricBlocked(err) {
				return stop(ctx, tx)
			}
			return err
		}
		if task.trace.Cause != "" {
			if err := s.saveSample(ctx, tx, a, task, &out, sample); err != nil {
				if metricBlocked(err) {
					return stop(ctx, tx)
				}
				return err
			}
		}
		return release(ctx, tx, s.Bus.Now().Add(time.Duration(cfg.IntervalSeconds)*time.Second).UnixMilli())
	}, nil
}
