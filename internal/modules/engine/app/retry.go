package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

const retrySource = "DEPLOY_RETRY"

// Optional: an installed deployment adapter must attest its own receipt.
// The coordinator cannot infer whether an external deployment failed from a
// step's status alone (the remote target could even have switched already).
type retryProvider interface {
	RetryDeployment(context.Context, *sql.Tx, contract.Task, []string) (api.Deployment, error)
	RetryCandidate(context.Context, *sql.Tx, access.Subject, api.DeployRetryRef, []string) bool
}

func (s *Service) retryCandidates(ctx context.Context, tx *sql.Tx, a access.Subject, x execution, plan api.GraphPlan, attempts []api.StepAttempt) {
	if (x.Source != "MANUAL" && x.Source != retrySource) || x.FinishedAt == 0 ||
		(x.Status != "failed" && x.Status != "partial" && x.Status != "cancelled") {
		return
	}
	h, ok := s.handlers[versionKey{"delivery.deploy", 1}].(retryProvider)
	if !ok || s.Demand(ctx, tx, "engine.run", contract.Scope(x.GraphID)) != nil {
		return
	}
	root := x
	if x.Source == retrySource {
		var err error
		root, err = load(ctx, tx, a.Space, x.Parent)
		if err != nil || root.GraphID != x.GraphID || root.Version != x.Version || root.Source != "MANUAL" {
			return
		}
	}
	for i, op := range attempts {
		if op.RetryRunID != "" || !(op.Status == "failed" && (x.Status == "failed" || x.Status == "partial") || op.Status == "review" && op.Checked && x.Status == "cancelled") {
			continue
		}
		_, batch := root.State.BatchDeploy(plan, root.Entry, op.Node)
		ref := api.DeployRetryRef{RunID: x.ID, Operation: op.Operation}
		attempts[i].RetryCandidate = len(batch) > 0 && h.RetryCandidate(ctx, tx, a, ref, batch)
	}
}

type retryPlan struct {
	impact api.DeployRetryPreview
	state  domain.Execution
	step   domain.Dispatch
	root   execution
}

func (s *Service) guardRetry(ctx context.Context, tx *sql.Tx, x execution) error {
	if x.Source != retrySource || x.State.RetryOf == nil || x.State.Invocation != "" || x.Parent == "" {
		return access.ErrDenied
	}
	var ok bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM engine_runs r
 JOIN engine_graphs g ON g.space_id=r.space_id AND g.id=r.graph_id AND g.latest=r.version
 JOIN engine_runs b ON b.space_id=r.space_id AND b.id=r.parent AND b.graph_id=r.graph_id AND b.version=r.version
 JOIN engine_attempts a ON a.space_id=r.space_id AND a.job=r.request_key
 WHERE r.space_id=? AND r.id=? AND r.source='DEPLOY_RETRY' AND r.request_key=? AND a.run_id=?
 AND b.source='MANUAL' AND r.entry=b.entry AND b.cause=r.cause AND b.input_digest=r.input_digest)`,
		x.ActorRecord.Space, x.ID, x.State.RetryOf.Operation, x.State.RetryOf.RunID).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return access.ErrConflict
	}
	return s.Background(ctx, tx, x.ActorRecord, "engine.read", contract.Scope(x.GraphID))
}

func failedAttempt(ctx context.Context, tx *sql.Tx, x *execution, operation string) (api.StepAttempt, error) {
	var a api.StepAttempt
	err := tx.QueryRowContext(ctx, `SELECT job,node,status,input_digest,generation,iteration FROM engine_attempts
 WHERE space_id=? AND run_id=? AND job=? ORDER BY generation DESC LIMIT 1`, x.ActorRecord.Space, x.ID, operation).
		Scan(&a.Operation, &a.Node, &a.Status, &a.InputDigest, &a.Generation, &a.Iteration)
	if err != nil {
		return a, checked(err)
	}
	if a.Generation < 1 || a.Iteration != 1 || x.FinishedAt == 0 {
		return a, access.ErrConflict
	}
	switch {
	case a.Status == "failed" && (x.Status == "failed" || x.Status == "partial"):
	case a.Status == "review" && x.Status == "cancelled":
		ok, err := work.JobChecked(ctx, tx, x.trace(), stepRoute, operation)
		if err != nil {
			return a, err
		}
		if !ok {
			return a, access.ErrConflict
		}
	default:
		return a, access.ErrConflict
	}
	settled, err := work.JobsSettled(ctx, tx, x.trace(), stepRoute)
	if err != nil {
		return a, err
	}
	if !settled {
		return a, access.ErrConflict
	}
	return a, nil
}

// A retry may itself fail. Keep the original batch as the parent and the
// immediately preceding attempt as the unique server-side idempotency key.
func (s *Service) inspectRetry(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.DeployRetryRef) (retryPlan, error) {
	var p retryPlan
	if !runKey.MatchString(ref.RunID) || !runKey.MatchString(ref.Operation) {
		return p, access.ErrInvalid
	}
	prev, err := load(ctx, tx, a.Space, ref.RunID)
	if err != nil {
		return p, err
	}
	for _, point := range []string{"engine.read", "engine.run"} {
		if err = s.Demand(ctx, tx, point, contract.Scope(prev.GraphID)); err != nil {
			return p, err
		}
	}
	att, err := failedAttempt(ctx, tx, &prev, ref.Operation)
	if err != nil {
		return p, err
	}
	var used bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM engine_runs
 WHERE space_id=? AND source='DEPLOY_RETRY' AND request_key=?)`, a.Space, ref.Operation).Scan(&used); err != nil {
		return p, err
	}
	if used {
		return p, access.ErrConflict
	}
	p.root = prev
	if prev.Source == retrySource {
		if prev.State.RetryOf == nil || prev.Parent == "" {
			return p, access.ErrConflict
		}
		p.root, err = load(ctx, tx, a.Space, prev.Parent)
		if err != nil {
			return p, err
		}
	}
	if p.root.Source != "MANUAL" || p.root.State.Invocation != "" || p.root.Parent != "" || p.root.State.RetryOf != nil ||
		prev.GraphID != p.root.GraphID || prev.Version != p.root.Version || prev.Entry != p.root.Entry ||
		prev.InputDigest != p.root.InputDigest || prev.Cause != p.root.Cause {
		return p, access.ErrConflict
	}
	plan, err := s.activePlan(ctx, tx, a.Space, api.GraphRef{ID: prev.GraphID, Version: prev.Version})
	if errors.Is(err, work.ErrUnavailable) {
		return p, access.ErrConflict
	}
	if err != nil {
		return p, err
	}
	if _, err = s.settings(ctx, tx, a, plan.Draft, prev.Entry); err != nil {
		return p, err
	}
	var peers []string
	p.step, peers = p.root.State.BatchDeploy(plan, p.root.Entry, att.Node)
	if len(peers) == 0 || domain.ValueDigest(p.step.Inputs) != att.InputDigest {
		return p, access.ErrConflict
	}
	handler, ok := s.handlers[versionKey{p.step.Step.Type, p.step.Step.Version}].(retryProvider)
	if !ok {
		return p, access.ErrConflict
	}
	p.state, err = p.root.State.SingleDeploy(p.root.Entry, p.step, ref)
	if err != nil {
		return p, access.ErrConflict
	}
	tmp := execution{ActorRecord: a, State: p.state, GraphRun: api.GraphRun{
		Source: retrySource, GraphID: prev.GraphID, Version: prev.Version, Entry: prev.Entry, InputDigest: prev.InputDigest, Parent: p.root.ID,
	}}
	task, err := snapshot(work.Job{}, &tmp, plan, p.step)
	if err != nil {
		return p, access.ErrConflict
	}
	prior, err := handler.RetryDeployment(ctx, tx, task, peers)
	if err != nil {
		return p, err
	}
	var project string
	if err = tx.QueryRowContext(ctx, "SELECT project_id FROM engine_graphs WHERE space_id=? AND id=?", a.Space, prev.GraphID).Scan(&project); err != nil {
		return p, err
	}
	if project == "" || project != prior.Input.ProjectID || s.CheckProject == nil {
		return p, access.ErrDenied
	}
	if err = s.CheckProject(ctx, tx, a, project, false); err != nil {
		return p, err
	}
	p.impact = api.DeployRetryPreview{Batch: p.root.ID, GraphID: prev.GraphID, Version: prev.Version, Node: att.Node, Previous: prior}
	return p, nil
}

func (s *Service) RetryPreview(ctx context.Context, ref api.DeployRetryRef) (api.DeployRetryPreview, error) {
	var out api.DeployRetryPreview
	err := s.Run(ctx, "engine.deploy.retry.preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		p, err := s.inspectRetry(ctx, tx, a, ref)
		out = p.impact
		return err
	})
	if err != nil {
		return api.DeployRetryPreview{}, err
	}
	return out, nil
}

func (s *Service) RetryReview(ctx context.Context, ref api.DeployRetryRef) (api.Ticket, error) {
	return s.Acknowledge(ctx, "engine.deploy.retry", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		p, err := s.inspectRetry(ctx, tx, a, ref)
		return p.impact, err
	})
}

func (s *Service) RetryDeploy(ctx context.Context, in api.DeployRetryApply) (api.GraphRun, error) {
	var out api.GraphRun
	err := s.Run(ctx, "engine.deploy.retry", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		p, err := s.inspectRetry(ctx, tx, a, in.Ref)
		if err != nil {
			return err
		}
		if err = s.ConsumeImpact(ctx, tx, in.Token, "engine.deploy.retry", p.impact); err != nil {
			return err
		}
		now := s.Bus.Now()
		x := execution{ActorRecord: a, State: p.state, GraphRun: api.GraphRun{
			ID: rand.Text(), GraphID: p.root.GraphID, Version: p.root.Version, Entry: p.root.Entry,
			Source: retrySource, Parent: p.root.ID, Cause: p.root.Cause, Actor: a.Member, InputDigest: p.root.InputDigest,
			Status: "running", StartedAt: now.UnixMilli(),
		}}
		record, err := json.Marshal(a)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO engine_runs(space_id,id,graph_id,version,entry,source,parent,cause,member,actor,request_key,input_digest,status,started_at,finished_at,snapshot)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,0,?)`, a.Space, x.ID, x.GraphID, x.Version, x.Entry, x.Source, x.Parent, x.Cause, x.Actor, record, in.Ref.Operation, x.InputDigest, x.Status, x.StartedAt, []byte{})
		if err != nil {
			return err
		}
		if err = s.enqueueStep(ctx, tx, &x, p.step, now); err != nil {
			return err
		}
		if err = s.persist(ctx, tx, &x); err != nil {
			return err
		}
		out = x.GraphRun
		return s.Bus.Audit(ctx, tx, x.trace(), "engine.deploy.retry", "ok")
	})
	if err != nil {
		return api.GraphRun{}, err
	}
	return out, nil
}
