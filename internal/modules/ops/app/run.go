package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/calendar"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

var batch = work.Spec{Module: "ops", Kind: "batch", Recovery: work.Retry}
var sweep = work.Spec{Module: "ops", Kind: "sweep", Recovery: work.Retry}

func (s *Service) savePlan(ctx context.Context, tx *sql.Tx, f snapshot) (string, error) {
	d := &f.Change.Definition
	if d.ID == "" {
		d.ID = rand.Text()
	}
	d.Revision++
	var next int64
	if d.Cron != "" {
		var err error
		next, err = calendar.NextTick(d.Cron, d.Zone, s.Bus.Now())
		if err != nil {
			return "", err
		}
	}
	raw, err := json.Marshal(f)
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO ops_plans(space_id,id,revision,member,next_at,snapshot) VALUES(?,?,?,?,?,?)
 ON CONFLICT(space_id,id) DO UPDATE SET revision=excluded.revision,next_at=excluded.next_at,snapshot=excluded.snapshot`, f.Actor.Space, d.ID, d.Revision, f.Actor.Member, next, raw)
	return d.ID, err
}

func (s *Service) enqueue(ctx context.Context, tx *sql.Tx, r *run) error {
	a := r.Frozen.Actor
	t := a.Trace(r.Summary.ID)
	t.Cause = r.Cause
	job, err := s.Bus.Enqueue(ctx, tx, t, batch, s.Bus.Now())
	if err != nil {
		return err
	}
	r.Job, r.Summary.Status, r.Prepared = job, "running", false
	return s.save(ctx, tx, r)
}
func (s *Service) start(ctx context.Context, tx *sql.Tx, f snapshot, due int64) (string, error) {
	return s.startWithCause(ctx, tx, f, due, rand.Text())
}

func (s *Service) startWithCause(ctx context.Context, tx *sql.Tx, f snapshot, due int64, cause string) (string, error) {
	return s.startRun(ctx, tx, f, due, cause, "")
}

func (s *Service) startRun(ctx context.Context, tx *sql.Tx, f snapshot, due int64, cause, request string) (string, error) {
	d := f.Change.Definition
	r := run{Frozen: f, Cause: cause, Summary: api.OpsSummary{OpsRef: api.OpsRef{ID: rand.Text()}, PlanID: d.ID, Due: due, Member: f.Actor.Member, StartedAt: s.Bus.Now().UnixMilli(), Name: d.Name, Kind: d.Kind}}
	if request != "" {
		r.Request, r.Summary.HostNode = request, f.Targets[0].Node
		// This public run ID is also the exact audit link. Never use a
		// caller-provided request key, a login session or a credential ID.
		r.Cause = r.Summary.ID
	}
	for _, v := range f.Targets {
		r.Results = append(r.Results, api.OpsResult{Node: v.Node, Batch: v.Batch, Status: "pending", Exit: -1, Before: v.Before})
	}
	return r.Summary.ID, s.enqueue(ctx, tx, &r)
}
func (s *Service) Apply(ctx context.Context, in api.OpsApply) (api.OpsReceipt, error) {
	var out api.OpsReceipt
	err := s.Run(ctx, "ops.apply", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		p, err := s.ticket(ctx, tx, a, in.ID)
		if err != nil {
			return err
		}
		if err = s.Consume(ctx, tx, in.Token, "ops.apply", p); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM ops_previews WHERE id=?", in.ID); err != nil {
			return err
		}
		ch := p.Frozen.Change
		switch ch.Action {
		case "save":
			out.PlanID, err = s.savePlan(ctx, tx, p.Frozen)
			if err != nil {
				return err
			}
			return s.Audit(ctx, tx, a, "ops.save", out.PlanID)
		case "run":
			out.RunID, err = s.start(ctx, tx, p.Frozen, 0)
		case "resolve", "retry", "resume":
			r, e := load(ctx, tx, a.Space, ch.Run.ID)
			if e != nil {
				return e
			}
			out.RunID = r.Summary.ID
			if ch.Action == "resolve" {
				for i, v := range r.Results {
					if v.Node == ch.Node {
						v.Status, v.Evidence, v.Retryable = ch.Outcome, ch.Evidence, false
						r.Results[i] = v
						if e = s.event(ctx, tx, &r, v); e != nil {
							return e
						}
					}
				}
				domain.Count(&r.Summary, r.Results)
				r.Summary.Status = terminal(r.Summary)
				err = s.save(ctx, tx, &r)
			} else {
				r.Failures, r.AfterBatch, r.Retry = 0, 0, ch.Action == "retry"
				err = s.enqueue(ctx, tx, &r)
			}
		default:
			return access.ErrInvalid
		}
		if err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "ops."+ch.Action, out.RunID)
	})
	if err != nil {
		return api.OpsReceipt{}, err
	}
	return out, nil
}
func terminal(v api.OpsSummary) string {
	if v.Unconfirmed > 0 {
		return "review"
	}
	if v.Pending > 0 {
		return "paused"
	}
	if v.Failed > 0 {
		return "failed"
	}
	return "success"
}
