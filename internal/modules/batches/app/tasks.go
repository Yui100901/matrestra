package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/batches/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/tasklist"
)

func classify(v api.BatchSummary) (string, string) {
	switch v.State {
	case "paused":
		return "pending", "paused"
	case "finished":
		if v.Counts.Unknown > v.Reconciled {
			return "pending", "unknown"
		}
		reason := v.Reason
		if reason == "unknown" {
			switch {
			case v.Counts.Failed > 0:
				reason = "failed"
			case v.Counts.Unknown > 0:
				reason = "reconciled"
			default:
				reason = domain.Outcome(v.Counts)
			}
		}
		if v.Counts.Failed > 0 || reason == "failed" || reason == "partial" || reason == "revoked" {
			return "failed", reason
		}
		return "finished", reason
	default:
		return "running", v.State
	}
}

// Do not progress a wave or settle a timeout while listing tasks.
func (s *Service) Tasks(ctx context.Context, q api.TaskQuery) (api.TaskPage, error) {
	var out api.TaskPage
	err := s.LocalRead(ctx, "batches.tasks", "batches.read", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := s.reader(ctx, tx)
		if err != nil {
			return err
		}
		if err := tasklist.Validate(q); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id,updated_at FROM batch_runs
 WHERE space_id=?1 AND (?2=0 OR (updated_at,id)<(?2,?3)) ORDER BY updated_at DESC,id DESC`, a.Space, q.Before, q.ID)
		if err != nil {
			return err
		}
		out, err = tasklist.Read(q, rows, func(rows *sql.Rows) (api.TaskSummary, error) {
			var v api.TaskSummary
			if err := rows.Scan(&v.ID, &v.UpdatedAt); err != nil {
				return api.TaskSummary{}, err
			}
			h, err := loadHeader(ctx, tx, a.Space, v.ID)
			if err != nil {
				return api.TaskSummary{}, err
			}
			if state, _ := classify(h.Summary); q.State != "" && state != q.State && h.Summary.Counts.Unknown == 0 {
				return api.TaskSummary{}, nil
			}
			if ok, err := visible(ctx, tx, h.Summary, allow); err != nil || !ok {
				return api.TaskSummary{}, err
			}
			if err := s.readFindings(ctx, tx, &h); err != nil {
				return api.TaskSummary{}, err
			}
			r := h.Summary
			v.State, v.Status = classify(r)
			if q.State != "" && v.State != q.State {
				return api.TaskSummary{}, nil
			}
			if err := h.readParameters(ctx, tx); err != nil {
				return api.TaskSummary{}, err
			}
			v.Batch = &api.BatchProgress{Action: r.Action, Parameters: h.Summary.Parameters, CurrentWave: r.CurrentWave, Waves: r.Waves, Counts: r.Counts, Reconciled: r.Reconciled}
			v.Object, v.Name, v.Actor = r.GroupID, r.GroupName, r.Owner
			return v, nil
		})
		return err
	})
	if err != nil {
		return api.TaskPage{}, err
	}
	return out, nil
}
