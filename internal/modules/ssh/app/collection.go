package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/modules/ssh/metrics"
	"github.com/Yui100901/matrestra/internal/modules/ssh/transport"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

const (
	collectionTimeout = 12 * time.Second
	collectionLease   = collectionTimeout + 5*time.Second
	freshness         = 5 * time.Minute
)

func (s *Service) summary(c api.SSHCollection) *api.SSHCollection {
	if c.Status == "" {
		return nil
	}
	// A process exit must not leave the UI stuck on "running".
	if c.Status == "running" && s.Bus.Now().UnixMilli() >= c.AttemptedAt+collectionLease.Milliseconds() {
		c.Status = "interrupted"
	}
	if c.SampledAt != 0 {
		c.ExpiresAt = c.SampledAt + freshness.Milliseconds()
	}
	return &c
}

func (s *Service) readSample(ctx context.Context, tx *sql.Tx, a access.Subject, out *api.SSHDetail) error {
	var c api.SSHCollection
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT collection_status,attempted_at,sampled_at,sample FROM ssh_bindings
 WHERE space_id=? AND node_id=? AND revision=?`, a.Space, out.Binding.NodeID, out.Binding.Revision).
		Scan(&c.Status, &c.AttemptedAt, &c.SampledAt, &raw); err != nil {
		return err
	}
	out.Collection = s.summary(c)
	if c.SampledAt != 0 {
		return json.Unmarshal(raw, &out.Sample)
	}
	return nil
}

type attempt struct {
	resources metrics.Resources
	actor     access.Subject
	target    contract.Target
	trace     work.Trace
	job       *work.Job
}

func (s *Service) beginSample(ctx context.Context, tx *sql.Tx, a access.Subject, in api.SSHRef, task *attempt, out *api.SSHCollection) error {
	t, err := s.freeze(ctx, tx, a, in.NodeID, "ssh.collect")
	if err != nil {
		return err
	}
	if t.Binding.SSHRef != in {
		return access.ErrConflict
	}
	var probe string
	if err = tx.QueryRowContext(ctx, `SELECT probe_status,collection_status,attempted_at,sampled_at FROM ssh_bindings
 WHERE space_id=? AND node_id=? AND revision=?`, a.Space, in.NodeID, in.Revision).
		Scan(&probe, &out.Status, &out.AttemptedAt, &out.SampledAt); err != nil {
		return err
	}
	if probe != "connected" {
		return access.ErrConflict
	}
	if c := s.summary(*out); c != nil && c.Status == "running" {
		*out = *c
		return nil // Share the current attempt. Never open a second channel.
	}
	// Count under the same writer lock that admits this attempt. Expired
	// leases do not reserve capacity after a crash. A suspended schedule does
	// not grant or revoke the ability to collect manually.
	policy, err := monitorPolicy(ctx, tx, a.Space)
	if err != nil {
		return err
	}
	if task.job != nil && !policy.Enabled {
		return access.ErrLimit
	}
	var active int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM ssh_bindings
 WHERE space_id=? AND collection_status='running' AND attempted_at>?`, a.Space, s.Bus.Now().Add(-collectionLease).UnixMilli()).Scan(&active); err != nil {
		return err
	}
	if active >= policy.Concurrency {
		return access.ErrLimit
	}
	task.actor, task.target, task.trace = a, t, a.Trace(in.NodeID)
	out.Status, out.AttemptedAt = "running", s.Bus.Now().UnixMilli()
	if _, err = tx.ExecContext(ctx, `UPDATE ssh_bindings SET collection_id=?,collection_status='running',attempted_at=?
 WHERE space_id=? AND node_id=? AND revision=?`, task.trace.Cause, out.AttemptedAt, a.Space, in.NodeID, in.Revision); err != nil {
		return err
	}
	return s.Bus.Audit(ctx, tx, task.trace, "ssh.collect_start", "ok")
}

func (s *Service) Collect(ctx context.Context, in api.SSHRef) (api.SSHCollection, error) {
	var task attempt
	var out api.SSHCollection
	err := s.Run(ctx, "ssh.collect", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		return s.beginSample(ctx, tx, a, in, &task, &out)
	})
	if err != nil {
		return api.SSHCollection{}, err
	}
	if task.trace.Cause == "" {
		return out, nil
	}

	sample, status, err := s.sample(ctx, &task)
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if err == nil {
		out.Status = status
		err = s.finish(saveCtx, task, &out, sample)
	}
	if err != nil {
		// Rebinding, logout or loss of authorization: no bytes or result from
		// this connection can be published, even if the peer reported success.
		if saveErr := s.discard(saveCtx, task); saveErr != nil {
			return api.SSHCollection{}, saveErr
		}
		return api.SSHCollection{}, err
	}
	return *s.summary(out), nil
}

func (s *Service) sample(ctx context.Context, task *attempt) (*api.SSHServerSample, string, error) {
	ctx, cancel := context.WithTimeout(ctx, collectionTimeout)
	defer cancel()
	var data *api.SSHServerSample
	var status string
	guard := func(ctx context.Context, tx *sql.Tx) error {
		if task.job != nil {
			if err := s.checkMetricJob(ctx, tx, *task.job, task.actor); err != nil {
				return err
			}
		} else if err := s.Check(ctx, tx, "vault.use"); err != nil {
			return err
		}
		var active bool
		if err := tx.QueryRowContext(ctx, `SELECT collection_id=? AND probe_status='connected' FROM ssh_bindings
 WHERE space_id=? AND node_id=?`, task.trace.Cause, task.actor.Space, task.trace.Target).Scan(&active); err != nil {
			return err
		}
		if !active {
			return access.ErrConflict
		}
		return nil
	}
	_, err := s.connect(ctx, task.actor, task.target, "ssh.collect", guard, func(client *ssh.Client) error {
		data, status = metrics.Read(client, &task.resources)
		return nil
	})
	deadline, _ := ctx.Deadline()
	switch {
	case errors.Is(err, transport.ErrHost):
		return nil, "", access.ErrConflict
	case errors.Is(err, transport.ErrAuth):
		return nil, "authentication_failed", nil
	case errors.Is(err, context.DeadlineExceeded), errors.Is(ctx.Err(), context.DeadlineExceeded), !time.Now().Before(deadline):
		return nil, "timeout", nil
	case errors.Is(err, context.Canceled):
		return nil, "interrupted", nil
	case errors.Is(err, transport.ErrNetwork):
		return nil, "unreachable", nil
	default:
		return data, status, err
	}
}

func (s *Service) finish(ctx context.Context, task attempt, out *api.SSHCollection, sample *api.SSHServerSample) error {
	return s.Run(ctx, "ssh.collect_result", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		return s.saveSample(ctx, tx, a, task, out, sample)
	})
}

func (s *Service) saveSample(ctx context.Context, tx *sql.Tx, a access.Subject, task attempt, out *api.SSHCollection, sample *api.SSHServerSample) error {
	live, err := s.freeze(ctx, tx, a, task.trace.Target, "ssh.collect")
	if err != nil {
		return err
	}
	if a != task.actor || live != task.target {
		return access.ErrConflict
	}
	var raw []byte
	if sample != nil {
		raw, err = json.Marshal(sample)
		if err != nil {
			return err
		}
		out.SampledAt = s.Bus.Now().UnixMilli()
	}
	res, err := tx.ExecContext(ctx, `UPDATE ssh_bindings SET collection_status=?,sampled_at=?,sample=coalesce(?,sample)
 WHERE space_id=? AND node_id=? AND revision=? AND collection_id=? AND collection_status='running'`,
		out.Status, out.SampledAt, raw, a.Space, task.trace.Target, live.Binding.Revision, task.trace.Cause)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return access.ErrConflict
	}
	outcome := "failed"
	if sample != nil {
		outcome = "ok"
	}
	if err := s.recordMetric(ctx, tx, task, *out, sample); err != nil {
		return err
	}
	return s.Bus.Audit(ctx, tx, task.trace, "ssh.collect_result."+out.Status, outcome)
}

func (s *Service) discard(ctx context.Context, task attempt) error {
	return s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE ssh_bindings SET collection_status='interrupted'
 WHERE space_id=? AND node_id=? AND revision=? AND collection_id=? AND collection_status='running'`,
			task.actor.Space, task.trace.Target, task.target.Binding.Revision, task.trace.Cause); err != nil {
			return err
		}
		return s.Bus.Audit(ctx, tx, task.trace, "ssh.collect_result.discarded", "failed")
	})
}
