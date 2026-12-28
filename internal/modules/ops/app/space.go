package app

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func (s *Service) stoppedResult(ctx context.Context, tx *sql.Tx, j work.Job, index int, result api.OpsResult) error {
	r, err := load(ctx, tx, j.Space, j.Target)
	if err != nil {
		return err
	}
	if r.Job != j.ID || r.Cause != j.Cause || r.Frozen.Actor.Space != j.Space || r.Frozen.Actor.Member != j.Subject || r.Frozen.Actor.Principal != j.Actor || index < 0 || index >= len(r.Results) {
		return work.ErrLease
	}
	old := r.Results[index]
	if old.Status != "unknown" || old.Node != result.Node || old.Attempt != result.Attempt || r.Summary.Status != "review" {
		return work.ErrLease
	}
	result.Retryable = false
	r.Results[index] = result
	domain.Count(&r.Summary, r.Results)
	r.Summary.Status = terminal(r.Summary)
	if r.Summary.Stopped > 0 && r.Summary.Unconfirmed == 0 {
		r.Summary.Status = "blocked"
	}
	if err := s.event(ctx, tx, &r, result); err != nil {
		return err
	}
	if err := s.save(ctx, tx, &r); err != nil {
		return err
	}
	return s.runAudit(ctx, tx, &r, "ops.receipt", j.Target)
}

// Freeze the original target list. An already-dispatched command keeps its
// attempt number and evidence. A fresh run is required for unsent targets.
func DrainSpace(ctx context.Context, tx *sql.Tx, space string, now int64) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM ops_previews WHERE space_id=?", space); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "SELECT snapshot FROM ops_runs WHERE space_id=? AND status IN ('running','paused')", space)
	if err != nil {
		return err
	}
	defer rows.Close()
	var runs []run
	for rows.Next() {
		r, err := read[run](rows)
		if err != nil {
			return err
		}
		if r.Frozen.Actor.Space != space {
			return access.ErrConflict
		}
		runs = append(runs, r)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range runs {
		for i := range r.Results {
			result := &r.Results[i]
			switch result.Status {
			case "inflight":
				result.Status = "unknown"
			case "pending":
				result.Status, result.Evidence = "blocked", "空间停写，未派发"
			default:
				continue
			}
			result.Retryable = false
		}
		domain.Count(&r.Summary, r.Results)
		r.Summary.Status = "blocked"
		if r.Summary.Unconfirmed > 0 {
			r.Summary.Status = "review"
		}
		r.Summary.UpdatedAt = now
		r.Summary.Revision++
		raw, err := json.Marshal(r)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE ops_runs SET status=?,snapshot=? WHERE space_id=? AND id=?", r.Summary.Status, raw, space, r.Summary.ID); err != nil {
			return err
		}
	}
	return nil
}

// Preserve the phase of interval plans. Missed one-shots expire and even a
// catch-up plan starts strictly after resume. The normal scheduler rechecks
// the live actor, frozen scope and current plan before the next dispatch.
func ResumeSpace(ctx context.Context, tx *sql.Tx, space string, now int64) error {
	rows, err := tx.QueryContext(ctx, "SELECT id,next_at,snapshot FROM ops_plans WHERE space_id=? AND next_at BETWEEN 1 AND ?", space, now)
	if err != nil {
		return err
	}
	defer rows.Close()
	type change struct {
		id   string
		next int64
	}
	var changes []change
	for rows.Next() {
		var id string
		var at int64
		var raw []byte
		if err = rows.Scan(&id, &at, &raw); err != nil {
			return err
		}
		var f snapshot
		if err = json.Unmarshal(raw, &f); err != nil {
			return err
		}
		d := f.Change.Definition
		if f.Actor.Space != space || d.ID != id {
			return access.ErrConflict
		}
		next, err := domain.NextStart(d.Cron, d.Zone, at, now)
		if err != nil {
			return err
		}
		changes = append(changes, change{id, next})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, change := range changes {
		if _, err = tx.ExecContext(ctx, "UPDATE ops_plans SET next_at=? WHERE space_id=? AND id=?", change.next, space, change.id); err != nil {
			return err
		}
	}
	return nil
}
