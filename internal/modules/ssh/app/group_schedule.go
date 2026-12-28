package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func (s *Service) registerGroupSchedule(w *work.Worker) {
	if s.InspectionGroup == nil {
		return
	}
	w.Timers = append(w.Timers, work.Schedule{ID: "ssh.group_tick", Spec: work.Spec{Module: "ssh", Kind: "group_tick", Recovery: work.Retry},
		Every: 5 * time.Second, Due: func(ctx context.Context, tx *sql.Tx, now time.Time) (bool, error) {
			var due bool
			stopped, maskErr := s.Bus.ScheduleExclusions(ctx, tx)
			if maskErr != nil {
				return false, maskErr
			}
			err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ssh_group_baselines b WHERE instr(?, '|'||space_id||'|')=0 AND next_at>0 AND next_at<=?
 AND NOT EXISTS(SELECT 1 FROM ssh_monitor_policies m WHERE m.space_id=b.space_id AND m.enabled=0))`, stopped, now.UnixMilli()).Scan(&due)
			return due, err
		}})
	w.Handlers[work.Route{Module: "ssh", Name: "group_tick"}] = func(context.Context, work.Job) (work.Command, error) { return s.groupSweep, nil }
}

// Scheduled reports use the existing service's authorized metric samples.
// No connection, host selection or credential is inherited from another job.
func (s *Service) groupSweep(ctx context.Context, tx *sql.Tx) error {
	now := s.Bus.Now().UnixMilli()
	stopped, maskErr := s.Bus.ScheduleExclusions(ctx, tx)
	if maskErr != nil {
		return maskErr
	}
	for range 4 {
		var actor, pinned []byte
		var space, id string
		var version, due int64
		var minutes int
		err := tx.QueryRowContext(ctx, `SELECT space_id,group_id,version,next_at,interval_minutes,actor,membership
 FROM ssh_group_baselines b WHERE instr(?, '|'||space_id||'|')=0 AND next_at>0 AND next_at<=?
 AND NOT EXISTS(SELECT 1 FROM ssh_monitor_policies m WHERE m.space_id=b.space_id AND m.enabled=0)
 ORDER BY next_at,space_id,group_id LIMIT 1`, stopped, now).Scan(&space, &id, &version, &due, &minutes, &actor, &pinned)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var a access.Subject
		if err = json.Unmarshal(actor, &a); err != nil {
			return err
		}
		if a.Space != space || minutes < 1 || minutes > 10080 {
			return access.ErrConflict
		}
		g, err := s.inspectionMembers(ctx, tx, a, id)
		if err == nil && (!g.manage || !bytes.Equal(pinned, g.membership)) {
			err = access.ErrDenied
		}
		if err == nil {
			err = s.groupMonitors(ctx, tx, space, g, minutes)
		}
		var next int64
		action := "ssh.group_inspection.paused"
		if err == nil {
			v, err := g.view(ctx, tx, space)
			if err != nil {
				return err
			}
			if v.Version != version || v.Stale {
				return access.ErrConflict
			}
			if err = s.recordGroup(ctx, tx, a, g, v, nil, now); err != nil {
				return err
			}
			cadence := inspectionCadence(0, minutes)
			next = due + ((now-due)/cadence+1)*cadence
			action = "ssh.group_inspection.scheduled"
		} else if !metricBlocked(err) && !errors.Is(err, access.ErrInvalid) {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE ssh_group_baselines SET next_at=? WHERE space_id=? AND group_id=? AND version=? AND next_at=?`, next, space, id, version, due); err != nil {
			return err
		}
		if err = s.Audit(ctx, tx, a, action, id); err != nil {
			return err
		}
	}
	return nil
}
