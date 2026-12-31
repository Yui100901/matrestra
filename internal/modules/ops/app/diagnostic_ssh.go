package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/remote/preflight"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// Recovery may revisit the coordinator, never a started SSH invocation.
// Keep the diagnostic receipt in the same transaction as each audit entry.
func (s *Service) runDiagnosticSSH(ctx context.Context, j work.Job) (work.Command, error) {
	var d diagnostic
	start := false
	err := s.Bus.Admit(ctx, j, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		d, err = findDiagnostic(ctx, tx, j.Space, j.Cause, j.Target)
		if err != nil {
			return err
		}
		p := d.Plan
		if p.Target.Channel != "ssh" || p.SSH == nil || p.Actor.Principal != j.Actor || p.Actor.Member != j.Subject {
			return work.ErrLease
		}
		now := s.Bus.Now().UnixMilli()
		if err = s.expire(ctx, tx, &d, now); err != nil {
			return err
		}
		if d.Status == "running" {
			return s.transition(ctx, tx, &d, "unknown", "receipt", "")
		}
		if d.Status != "queued" {
			return nil
		}
		if s.recheckDiagnostic(ctx, tx, p) != nil {
			return s.transition(ctx, tx, &d, "rejected", "changed", "")
		}
		d.Deadline = now + 15000
		start = true
		return s.transition(ctx, tx, &d, "running", "", "")
	})
	if err != nil || !start {
		return nil, err
	}
	guard := func(ctx context.Context, tx *sql.Tx) error {
		if err := s.Bus.CheckLease(ctx, tx, j); err != nil {
			return err
		}
		live, err := findDiagnostic(ctx, tx, j.Space, j.Cause, j.Target)
		if err != nil || live.Status != "running" || live.Deadline <= s.Bus.Now().UnixMilli() {
			return access.ErrDenied
		}
		return s.recheckDiagnostic(ctx, tx, d.Plan)
	}
	call, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	f := d.Plan.SSH
	v, err := s.Invoke(call, Call{RunID: d.Plan.ID, Actor: d.Plan.Actor, Target: f.Hosts[0], Definition: f.Change.Definition, Policy: f.Policies[j.Target]}, guard)
	status, reason, output := "unknown", "receipt", ""
	switch {
	case preflight.Code(err) != "" || errors.Is(err, access.ErrDenied) || errors.Is(err, access.ErrConflict):
		status, reason = "rejected", "ssh"
	case err != nil || call.Err() != nil:
		// No authoritative exit code. Do not retry on another channel.
	case v.Status == "blocked":
		status, reason = "rejected", "ssh"
	case v.Status == "success" && v.Exit == 0 || v.Status == "failed" && v.Exit != 0 || v.Status == "timeout" && v.Exit == -1:
		status, reason = v.Status, ""
		output = domain.SafeOutput(strings.TrimSpace(v.Output + "\n" + v.Stderr))
	}
	err = s.Bus.RecordResult(ctx, j, func(ctx context.Context, tx *sql.Tx, stopped bool) error {
		live, err := findDiagnostic(ctx, tx, j.Space, j.Cause, j.Target)
		if err != nil {
			return err
		}
		if live.Status != "running" && live.Status != "unknown" {
			return work.ErrLease
		}
		return s.transition(ctx, tx, &live, status, reason, output)
	})
	return nil, err
}
