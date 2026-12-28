package app

import (
	"context"
	"database/sql"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func (s *Service) SchedulePreview(ctx context.Context, in api.OpsTiming) (api.OpsOccurrences, error) {
	err := s.LocalRead(ctx, "ops.list", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		_, err := s.ScopeFilter(ctx, tx, "ops.schedule")
		return err
	})
	if err != nil {
		return api.OpsOccurrences{}, err
	}
	now := s.Bus.Now().UnixMilli()
	cursor := now
	out := api.OpsOccurrences{Starts: []int64{}}
	for range 5 {
		at, err := domain.NextStart(in.Cron, in.Zone, now, cursor)
		if err != nil || at == 0 && len(out.Starts) == 0 {
			return api.OpsOccurrences{}, access.ErrInvalid
		}
		if at == 0 {
			break
		}
		out.Starts = append(out.Starts, at)
		cursor = at
	}
	return out, nil
}

// One record per plan and due instant. A long outage is coalesced into one
// recorded miss. Never replay a backlog of potentially disruptive commands.
func (s *Service) schedule(ctx context.Context, j work.Job) (work.Command, error) {
	return func(ctx context.Context, tx *sql.Tx) error {
		now := s.Bus.Now()
		stopped, maskErr := s.Bus.ScheduleExclusions(ctx, tx)
		if maskErr != nil {
			return maskErr
		}
		rows, err := tx.QueryContext(ctx, "SELECT space_id,id,next_at FROM ops_plans WHERE instr(?, '|'||space_id||'|')=0 AND (next_at>0 AND next_at<=?) ORDER BY next_at,id LIMIT 24", stopped, now.UnixMilli())
		if err != nil {
			return err
		}
		defer rows.Close()
		type tick struct {
			space, id string
			due       int64
		}
		var items []tick
		for rows.Next() {
			var v tick
			if err := rows.Scan(&v.space, &v.id, &v.due); err != nil {
				return err
			}
			items = append(items, v)
		}
		if err = rows.Err(); err != nil {
			return err
		}
		for _, v := range items {
			f, err := read[snapshot](tx.QueryRowContext(ctx, "SELECT snapshot FROM ops_plans WHERE space_id=? AND id=?", v.space, v.id))
			if err != nil {
				return err
			}
			d := f.Change.Definition
			next, err := domain.NextStart(d.Cron, d.Zone, v.due, now.UnixMilli())
			if err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, "UPDATE ops_plans SET next_at=? WHERE space_id=? AND id=? AND next_at=?", next, v.space, v.id, v.due); err != nil {
				return err
			}
			res, err := tx.ExecContext(ctx, "INSERT INTO ops_ticks(space_id,plan_id,member,name,due,at,status,run_id,plan_revision) VALUES(?,?,?,?,?,?,'pending','',?) ON CONFLICT(space_id,plan_id,due) DO NOTHING", v.space, v.id, f.Actor.Member, d.Name, v.due, now.UnixMilli(), d.Revision)
			if err != nil {
				return err
			}
			n, err := res.RowsAffected()
			if err != nil {
				return err
			}
			if n == 0 {
				continue
			}
			var active int
			if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM ops_runs WHERE space_id=? AND plan_id=? AND status IN ('running','review','paused')", v.space, v.id).Scan(&active); err != nil {
				return err
			}
			grace := time.Minute
			if domain.Interval(d.Cron) {
				regular, err := domain.NextStart(d.Cron, d.Zone, v.due, v.due)
				if err != nil {
					return err
				}
				grace = min(grace, time.Duration(regular-v.due)*time.Millisecond)
			}
			missed := now.Sub(time.UnixMilli(v.due)) >= grace
			status, id := "scheduled", ""
			switch {
			case missed && d.Missed == "skip":
				status = "missed"
			case active > 0:
				status = "overlap"
			case f.Actor.Space != v.space || d.ID != v.id || s.validate(ctx, tx, f) != nil:
				status = "blocked"
			default:
				if missed {
					status = "catchup"
				}
				id, err = s.start(ctx, tx, f, v.due)
				if err != nil {
					return err
				}
			}
			if _, err = tx.ExecContext(ctx, "UPDATE ops_ticks SET status=?,run_id=? WHERE space_id=? AND plan_id=? AND due=?", status, id, v.space, v.id, v.due); err != nil {
				return err
			}
			if err = s.Audit(ctx, tx, f.Actor, "ops."+status, v.id); err != nil {
				return err
			}
		}
		return nil
	}, nil
}
