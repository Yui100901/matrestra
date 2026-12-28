package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

var stepRoute = work.Route{Module: "engine", Name: "step"}
var runKey = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)

type execution struct {
	api.GraphRun
	ActorRecord access.Subject
	State       domain.Execution
}

func (x *execution) trace() work.Trace {
	return work.Trace{Space: x.ActorRecord.Space, Actor: x.ActorRecord.Principal, Subject: x.Actor, Target: x.ID, Cause: x.Cause}
}

type scanner interface{ Scan(...any) error }

func readRun(row scanner) (execution, error) {
	var x execution
	var actor, snapshot []byte
	err := row.Scan(&x.ID, &x.GraphID, &x.Version, &x.Entry, &x.Source, &x.Parent, &x.Cause, &x.Actor, &x.InputDigest, &x.Status, &x.StartedAt, &x.FinishedAt, &actor, &snapshot)
	if err != nil {
		return x, checked(err)
	}
	if err := json.Unmarshal(actor, &x.ActorRecord); err != nil {
		return x, err
	}
	err = json.Unmarshal(snapshot, &x.State)
	return x, err
}
func load(ctx context.Context, tx *sql.Tx, space, id string) (execution, error) {
	return readRun(tx.QueryRowContext(ctx, `SELECT id,graph_id,version,entry,source,parent,cause,member,input_digest,status,started_at,finished_at,actor,snapshot
 FROM engine_runs WHERE space_id=? AND id=?`, space, id))
}

func (s *Service) Start(ctx context.Context, in api.StartGraph) (api.GraphRun, error) {
	var out api.GraphRun
	var refused error
	err := s.Run(ctx, "engine.start", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Demand(ctx, tx, "engine.run", contract.Scope(in.ID)); err != nil {
			return err
		}
		l := api.RuleLog{Entry: in.Entry, Source: "MANUAL", Actor: a.Member}
		plan, err := s.activePlan(ctx, tx, a.Space, in.GraphRef)
		if errors.Is(err, work.ErrUnavailable) {
			err = access.ErrConflict
		}
		if err == nil {
			err = s.checkEnvironment(ctx, tx, a, in.ID, plan.Draft, in.Entry, "MANUAL")
		}
		if err == nil {
			var inputs []api.GraphValue
			inputs, err = s.entryValues(ctx, tx, a, plan, in.Entry, "MANUAL", in.Inputs)
			if err == nil && in.Service != nil {
				err = s.checkServiceStart(ctx, tx, a, plan.Draft, in, inputs)
			}
			if err == nil && in.Artifact != nil {
				err = s.checkArtifactStart(ctx, tx, a, plan, in, inputs)
			}
			if err == nil {
				err = s.checkProducts(ctx, tx, a, plan, in.ID, in.Entry, inputs, "", nil)
			}
		}
		if err != nil {
			l.Reason = rejection(err)
			if l.Reason == "" || !runKey.MatchString(in.ID) {
				return err
			}
			refused = err
			return s.logTrigger(ctx, tx, a.Space, in.ID, "", l)
		}
		out, err = s.start(ctx, tx, a, in, "MANUAL", "", "")
		if err != nil {
			return err
		}
		l.Reason, l.RunID = "started", out.ID
		return s.logTrigger(ctx, tx, a.Space, in.ID, "", l)
	})
	if err != nil {
		return api.GraphRun{}, err
	}
	return out, refused
}

// Source, parent and cause come from the receiving channel, never a
// field on a manual request. Every new start uses the active publication.
func (s *Service) start(ctx context.Context, tx *sql.Tx, a access.Subject, in api.StartGraph, source, parent, cause string) (api.GraphRun, error) {
	return s.launch(ctx, tx, a, in, source, parent, cause, "")
}

func (s *Service) launch(ctx context.Context, tx *sql.Tx, a access.Subject, in api.StartGraph, source, parent, cause, invocation string) (api.GraphRun, error) {
	var empty api.GraphRun
	if !runKey.MatchString(in.Key) || in.Version < 1 {
		return empty, access.ErrInvalid
	}
	p, err := s.version(ctx, tx, a.Space, in.GraphRef)
	if err != nil {
		return empty, err
	}
	if !p.Available {
		return empty, access.ErrConflict
	}
	for _, step := range p.Plan.Steps {
		if step.Provider != "engine" && s.handlers[versionKey{step.Type, step.Version}] == nil {
			return empty, access.ErrConflict
		}
	}
	var latest int64
	if err := tx.QueryRowContext(ctx, "SELECT latest FROM engine_graphs WHERE space_id=? AND id=?", a.Space, in.ID).Scan(&latest); err != nil {
		return empty, err
	}
	if invocation == "" && in.Version != latest {
		return empty, access.ErrConflict
	}
	if err := s.checkEnvironment(ctx, tx, a, in.ID, p.Plan.Draft, in.Entry, source); err != nil {
		return empty, err
	}
	inputs, err := s.entryValues(ctx, tx, a, p.Plan, in.Entry, source, in.Inputs)
	if err != nil {
		return empty, err
	}
	if source != "UPSTREAM" && source != "MANUAL" {
		if err := s.checkProducts(ctx, tx, a, p.Plan, in.ID, in.Entry, inputs, "", nil); err != nil {
			return empty, err
		}
	}
	digest := domain.ValueDigest(inputs)
	var previous string
	err = tx.QueryRowContext(ctx, "SELECT id FROM engine_runs WHERE space_id=? AND member=? AND source=? AND request_key=?", a.Space, a.Member, source, in.Key).Scan(&previous)
	if err == nil {
		x, err := load(ctx, tx, a.Space, previous)
		if err != nil {
			return empty, err
		}
		if x.GraphID != in.ID || x.Version != in.Version || x.Entry != in.Entry || x.InputDigest != digest || x.Parent != parent || x.State.Invocation != invocation || (invocation != "" && x.Cause != cause) {
			return empty, access.ErrConflict
		}
		return x.GraphRun, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return empty, err
	}
	if cause == "" {
		cause = rand.Text()
	}
	now := s.Bus.Now()
	x := execution{ActorRecord: a, State: domain.Begin(p.Plan, in.Entry, inputs), GraphRun: api.GraphRun{
		ID: rand.Text(), GraphID: in.ID, Version: in.Version, Entry: in.Entry, Source: source, Parent: parent, Cause: cause, Actor: a.Member, InputDigest: digest, Status: "running", StartedAt: now.UnixMilli(),
	}}
	x.State.Invocation = invocation
	actor, err := json.Marshal(a)
	if err != nil {
		return empty, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO engine_runs(space_id,id,graph_id,version,entry,source,parent,cause,member,actor,request_key,input_digest,status,started_at,finished_at,snapshot)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,0,?)`, a.Space, x.ID, x.GraphID, x.Version, x.Entry, source, parent, cause, x.Actor, actor, in.Key, digest, x.Status, x.StartedAt, []byte{})
	if err != nil {
		return empty, err
	}
	if err := s.Bus.Audit(ctx, tx, x.trace(), "engine.start", "ok"); err != nil {
		return empty, err
	}
	if err := s.advance(ctx, tx, &x, p.Plan); err != nil {
		return empty, err
	}
	return x.GraphRun, nil
}

func (s *Service) advance(ctx context.Context, tx *sql.Tx, x *execution, plan api.GraphPlan) error {
	now := s.Bus.Now()
	dispatches, status := x.State.Advance(plan, now)
	x.Status = status
	for _, d := range dispatches {
		if err := s.enqueueStep(ctx, tx, x, d, now); err != nil {
			return err
		}
	}
	return s.persist(ctx, tx, x)
}

func (s *Service) enqueueStep(ctx context.Context, tx *sql.Tx, x *execution, d domain.Dispatch, now time.Time) error {
	due := now
	if d.DueAt != 0 {
		due = time.UnixMilli(d.DueAt)
	}
	// The job retries the coordinator. The durable marker in prepare
	// decides whether the provider may be called, queried, or only reviewed.
	job, err := s.Bus.Enqueue(ctx, tx, x.trace(), work.Spec{Module: stepRoute.Module, Kind: stepRoute.Name, Recovery: work.Retry}, due)
	if err != nil {
		return err
	}
	if d.Node.Type == "engine.call" {
		if err := s.bindCall(ctx, tx, *x, d, job); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO engine_attempts(space_id,run_id,node,iteration,job,recovery,status,input_digest)
   VALUES(?,?,?,?,?,?,'queued',?)`, x.ActorRecord.Space, x.ID, d.Node.ID, d.Iteration, job, d.Step.Recovery, domain.ValueDigest(d.Inputs)); err != nil {
		return err
	}
	return nil
}

func (s *Service) persist(ctx context.Context, tx *sql.Tx, x *execution) error {
	return s.persistResult(ctx, tx, x, x.Status != "cancelled")
}

func (s *Service) persistResult(ctx context.Context, tx *sql.Tx, x *execution, allowDownstream bool) error {
	snapshot, err := json.Marshal(x.State)
	if err != nil {
		return err
	}
	if x.Status != "running" && x.Status != "review" {
		x.FinishedAt = s.Bus.Now().UnixMilli()
	}
	if _, err := tx.ExecContext(ctx, `UPDATE engine_runs SET updated_at=?,status=?,finished_at=?,snapshot=? WHERE space_id=? AND id=?`, s.Bus.Now().UnixMilli(), x.Status, x.FinishedAt, snapshot, x.ActorRecord.Space, x.ID); err != nil {
		return err
	}
	if x.Status == "running" {
		return nil
	}
	// Revocation, forced stops, closing an unresolved review, retries and
	// isolated computations must never launch unrelated automations.
	if allowDownstream && x.Status != "review" && x.State.Invocation == "" && x.Source != retrySource && x.State.RetryOf == nil {
		if err := s.downstream(ctx, tx, x); err != nil {
			return err
		}
	}
	outcome := "failed"
	if x.Status == "success" {
		outcome = "ok"
	} else if x.Status == "review" {
		outcome = "unknown"
	}
	return s.Bus.Audit(ctx, tx, x.trace(), "engine."+x.Status, outcome)
}

func (s *Service) History(ctx context.Context, ref api.GraphRef) ([]api.GraphRun, error) {
	out := []api.GraphRun{}
	err := s.LocalRead(ctx, "engine.history", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Demand(ctx, tx, "engine.read", contract.Scope(ref.ID)); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id,graph_id,version,entry,source,parent,cause,member,input_digest,status,started_at,finished_at
   FROM engine_runs WHERE space_id=? AND graph_id=? AND (?=0 OR version=?) ORDER BY started_at DESC,rowid DESC LIMIT 100`, a.Space, ref.ID, ref.Version, ref.Version)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v api.GraphRun
			if err := rows.Scan(&v.ID, &v.GraphID, &v.Version, &v.Entry, &v.Source, &v.Parent, &v.Cause, &v.Actor, &v.InputDigest, &v.Status, &v.StartedAt, &v.FinishedAt); err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return out, err
}

func (s *Service) Progress(ctx context.Context, ref api.RunRef) (api.RunDetail, error) {
	var out api.RunDetail
	err := s.LocalRead(ctx, "engine.progress", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		x, err := load(ctx, tx, a.Space, ref.ID)
		if err != nil {
			return err
		}
		if err := s.Demand(ctx, tx, "engine.read", contract.Scope(x.GraphID)); err != nil {
			return err
		}
		// Do not return original entry inputs or intermediate provider data.
		p, err := s.version(ctx, tx, a.Space, api.GraphRef{ID: x.GraphID, Version: x.Version})
		if err != nil {
			return err
		}
		if _, err := s.settings(ctx, tx, a, p.Plan.Draft, x.Entry); err != nil {
			return err
		}
		out = api.RunDetail{Run: x.GraphRun, Steps: slices.Clone(x.State.Steps), Attempts: []api.StepAttempt{}, RetryOf: x.State.RetryOf}
		if x.State.RetryOf != nil {
			// Input snapshots are not successful or skipped executions in this retry.
			out.Steps = slices.DeleteFunc(out.Steps, func(st api.RunStep) bool { return st.Node == x.Entry || st.Status == "skipped" })
		}
		for i, st := range out.Steps {
			if !slices.ContainsFunc(p.Plan.Draft.Nodes, func(n api.GraphNode) bool { return n.ID == st.Node && n.Type == "engine.end" }) {
				out.Steps[i].Outputs = []api.GraphValue{}
			}
		}
		rows, err := tx.QueryContext(ctx, `SELECT job,node,iteration,generation,recovery,status,input_digest,started_at,finished_at,
   COALESCE((SELECT r.id FROM engine_runs r WHERE r.space_id=a.space_id AND r.source='DEPLOY_RETRY' AND r.request_key=a.job AND r.graph_id=?),'')
   FROM engine_attempts a WHERE space_id=? AND run_id=? ORDER BY a.rowid`, x.GraphID, a.Space, ref.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var op api.StepAttempt
			if err := rows.Scan(&op.Operation, &op.Node, &op.Iteration, &op.Generation, &op.Recovery, &op.Status, &op.InputDigest, &op.StartedAt, &op.FinishedAt, &op.RetryRunID); err != nil {
				return err
			}
			out.Attempts = append(out.Attempts, op)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		out.CanAbandon, err = s.canAbandon(ctx, tx, a, &x, out.Attempts)
		if err == nil && p.Available {
			s.retryCandidates(ctx, tx, a, x, p.Plan, out.Attempts)
		}
		return err
	})
	return out, err
}

func (s *Service) Cancel(ctx context.Context, ref api.RunRef) error {
	return s.Run(ctx, "engine.cancel", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		x, err := load(ctx, tx, a.Space, ref.ID)
		if err != nil {
			return err
		}
		if err := s.Demand(ctx, tx, "engine.run", contract.Scope(x.GraphID)); err != nil {
			return err
		}
		if x.Status != "running" {
			return access.ErrConflict
		}
		if err := s.Audit(ctx, tx, a, "engine.cancel", ref.ID); err != nil {
			return err
		}
		return s.stop(ctx, tx, &x, "cancelled")
	})
}
func (s *Service) stop(ctx context.Context, tx *sql.Tx, x *execution, reason string) error {
	rows, err := tx.QueryContext(ctx, `SELECT job FROM engine_attempts WHERE space_id=? AND run_id=? AND status IN ('queued','running','query','verify')`, x.ActorRecord.Space, x.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, job := range ids {
		if err := s.Bus.CancelQueued(ctx, tx, x.trace(), stepRoute, job); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE engine_attempts SET status=CASE WHEN status='queued' THEN 'cancelled' ELSE 'review' END,finished_at=?
 WHERE space_id=? AND run_id=? AND status IN ('queued','running','query','verify')`, s.Bus.Now().UnixMilli(), x.ActorRecord.Space, x.ID); err != nil {
		return err
	}
	for i, st := range x.State.Steps {
		if slices.Contains([]string{"pending", "running", "waiting"}, st.Status) {
			x.State.Steps[i].Status = "cancelled"
			x.State.Steps[i].Reason = reason
		}
	}
	x.Status = "cancelled"
	allow := reason == "cancelled"
	if allow {
		// Stopping an in-flight external step can leave an unknown receipt.
		var pending bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM engine_attempts WHERE space_id=? AND run_id=? AND status='review')", x.ActorRecord.Space, x.ID).Scan(&pending); err != nil {
			return err
		}
		allow = !pending
	}
	return s.persistResult(ctx, tx, x, allow)
}
