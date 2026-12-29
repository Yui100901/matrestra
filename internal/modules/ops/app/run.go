package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

var batch = work.Spec{Module: "ops", Kind: "batch", Recovery: work.Retry}
var sweep = work.Spec{Module: "ops", Kind: "sweep", Recovery: work.Retry}

func (s *Service) savePlan(ctx context.Context, tx *sql.Tx, f snapshot) (string, error) {
	d := &f.Change.Definition
	if d.ID == "" {
		id, err := access.CreationID(f.Actor, "ops.save", f.Change.RequestID)
		if err != nil {
			return "", err
		}
		d.ID, f.Change.RequestID = id, ""
	}
	d.Revision++
	now := s.Bus.Now().UnixMilli()
	var next int64
	if d.Cron != "" {
		var err error
		next, err = domain.NextStart(d.Cron, d.Zone, now, now)
		if err != nil || next == 0 {
			return "", access.ErrInvalid
		}
	}
	raw, err := json.Marshal(f)
	if err != nil {
		return "", err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO ops_plans(space_id,id,revision,member,next_at,snapshot) VALUES(?,?,?,?,?,?)
 ON CONFLICT(space_id,id) DO UPDATE SET revision=excluded.revision,next_at=excluded.next_at,snapshot=excluded.snapshot
 WHERE ops_plans.member=excluded.member AND ops_plans.revision=excluded.revision-1`, f.Actor.Space, d.ID, d.Revision, f.Actor.Member, next, raw)
	if err != nil {
		return "", err
	}
	if n, err := result.RowsAffected(); err != nil {
		return "", err
	} else if n != 1 {
		return "", access.ErrConflict
	}
	// Archive the editable definition only. Host bindings, administrator
	// policies and the original actor's grants must never be copied back.
	definition, err := json.Marshal(d)
	if err != nil {
		return "", err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO ops_plan_versions(space_id,plan_id,member,revision,created_at,definition)
 VALUES(?,?,?,?,?,?)`, f.Actor.Space, d.ID, f.Actor.Member, d.Revision, now, definition); err != nil {
		return "", err
	}
	return d.ID, nil
}

// Reserve this wave only. Aliases and different accounts for the same
// trusted SSH host share a slot, including across space boundaries.
func (s *Service) reserveBatch(ctx context.Context, tx *sql.Tx, r *run) error {
	var keys []string
	for _, i := range next(r) {
		if i >= len(r.Frozen.Hosts) {
			return access.ErrConflict
		}
		keys = append(keys, r.Frozen.Hosts[i].Binding.Trusted.Fingerprint)
	}
	t := r.Frozen.Actor.Trace(r.Summary.ID)
	t.Cause = r.Cause
	return s.Bus.SetQueuedResources(ctx, tx, t, work.Route{Module: batch.Module, Name: batch.Kind}, r.Job, keys)
}

func (s *Service) enqueue(ctx context.Context, tx *sql.Tx, r *run) error {
	if err := sessionAvailable(ctx, tx, r); err != nil {
		return err
	}
	a := r.Frozen.Actor
	t := a.Trace(r.Summary.ID)
	t.Cause = r.Cause
	job, err := s.Bus.Enqueue(ctx, tx, t, batch, s.Bus.Now())
	if err != nil {
		return err
	}
	r.Job, r.Summary.Status, r.Prepared = job, "running", false
	if err := s.reserveBatch(ctx, tx, r); err != nil {
		return err
	}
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
	// Only a new, explicit run has a browser request key. Scheduled and
	// controlled operations retain their own dispatch identity.
	if f.Change.RequestID != "" {
		id, err := access.CreationID(f.Actor, "ops.run", f.Change.RequestID)
		if err != nil {
			return "", err
		}
		r.Summary.ID, r.Frozen.Change.RequestID = id, ""
	}
	startSession(&r)
	if err := s.enqueue(ctx, tx, &r); err != nil {
		return "", err
	}
	if d.Segment != nil && due == 0 && d.Cron == "" {
		if err := recordSegment(ctx, tx, f.Actor, *d.Segment, r.Summary.ID); err != nil {
			return "", err
		}
	}
	return r.Summary.ID, nil
}
func (s *Service) Apply(ctx context.Context, in api.OpsApply) (api.OpsReceipt, error) {
	var out api.OpsReceipt
	err := s.Run(ctx, "ops.apply", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		p, err := s.ticket(ctx, tx, a, in.ID)
		if err != nil {
			return err
		}
		if p.requiresProof() {
			err = s.Consume(ctx, tx, in.Token, "ops.apply", p)
		} else if !p.direct() || in.Token != "" {
			err = s.ConsumeImpact(ctx, tx, in.Token, "ops.apply", p)
		}
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM ops_previews WHERE id=?", in.ID); err != nil {
			return err
		}
		ch := p.Frozen.Change
		if ch.SavedTarget != nil {
			if err := s.confirmTargets(ctx, tx, a, *ch.SavedTarget, ch.Definition.Nodes); err != nil {
				return err
			}
			// Scheduled and queued work always retain the confirmed list.
			p.Frozen.Change.SavedTarget = nil
		}
		switch ch.Action {
		case "save":
			out.PlanID, err = s.savePlan(ctx, tx, p.Frozen)
			if err != nil {
				return err
			}
			return s.Audit(ctx, tx, a, "ops.save", out.PlanID)
		case "run":
			out.RunID, err = s.start(ctx, tx, p.Frozen, 0)
		case "resolve", "retry", "resume", "retire":
			r, e := load(ctx, tx, a.Space, ch.Run.ID)
			if e != nil {
				return e
			}
			out.RunID = r.Summary.ID
			if ch.Action == "retire" {
				err = s.stopRemaining(ctx, tx, &r, p)
			} else if ch.Action == "resolve" {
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
	if v.CommandStops > 0 {
		return "stopped"
	}
	return "success"
}
