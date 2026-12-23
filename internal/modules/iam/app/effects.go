package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// Remember every independent grant, including overlapping tuples on the
// same binding exactly once. This is evidence, never a source of authority.
func remember(ctx context.Context, tx *sql.Tx, id string, t module.Target, grants []api.Source) error {
	seen := map[string]bool{}
	for _, g := range grants {
		if seen[g.BindingID] {
			continue
		}
		seen[g.BindingID] = true
		if _, err := tx.ExecContext(ctx, `INSERT INTO iam_operation_sources
 (space_id,operation_id,target_id,target_revision,permission,capability_version,binding_id,binding_revision,role_revision,member_revision)
 VALUES(?,?,?,?,?,?,?,?,?,?)`, t.Space, id, t.ID, t.Revision, g.Permission, g.Version, g.BindingID, g.BindingRevision, g.RoleRevision, g.MemberRevision); err != nil {
			return err
		}
	}
	return nil
}

// At least one of the original binding and role revisions must still
// authorize the exact target, action and capability version.
func original(ctx context.Context, tx *sql.Tx, id string, t module.Target, grants []api.Source) error {
	for _, g := range grants {
		var one int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM iam_operation_sources
 WHERE space_id=? AND operation_id=? AND target_id=? AND target_revision=? AND permission=?
 AND capability_version=? AND binding_id=? AND binding_revision=? AND role_revision=? AND member_revision=?`,
			t.Space, id, t.ID, t.Revision, g.Permission, g.Version, g.BindingID, g.BindingRevision, g.RoleRevision, g.MemberRevision).Scan(&one)
		if err == nil {
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	return ErrDenied
}

func (s *Service) Operate(ctx context.Context, in api.ObjectRef) (api.Operation, error) {
	var out api.Operation
	err := s.run(ctx, "objects.operate", "", func(ctx context.Context, tx *sql.Tx, a identity) error {
		p := s.objects[in.Module]
		t, sources, err := s.target(ctx, tx, a, in, p.Operate)
		if err != nil {
			return err
		}
		out = api.Operation{ID: rand.Text(), Sources: sources}
		if err := p.Apply(ctx, tx, a.space.ID, t.ID, p.Operate, out.ID); err != nil {
			return err
		}
		return s.bus.Audit(ctx, tx, a.trace(t.ID), p.Operate, "ok")
	})
	if err != nil {
		return api.Operation{}, err
	}
	return out, nil
}

const deployJob = "objects.deploy"

func (s *Service) Deploy(ctx context.Context, in api.ObjectRef) (api.Operation, error) {
	var out api.Operation
	err := s.run(ctx, deployJob, "", func(ctx context.Context, tx *sql.Tx, a identity) error {
		t, sources, err := s.target(ctx, tx, a, in, s.objects[in.Module].Deploy)
		if err != nil {
			return err
		}
		spec := work.Spec{Module: in.Module, Kind: deployJob, Recovery: work.Retry}
		id, err := s.bus.Enqueue(ctx, tx, a.trace(t.ID), spec, s.bus.Now())
		if errors.Is(err, work.ErrFull) {
			return ErrLimit
		}
		if err != nil {
			return err
		}
		out = api.Operation{ID: id, Sources: sources}
		return remember(ctx, tx, id, t, sources)
	})
	if err != nil {
		return api.Operation{}, err
	}
	return out, nil
}

func (s *Service) RegisterObjectJobs(w *work.Worker) {
	for id, provider := range s.objects {
		if provider.ScopeOnly {
			continue
		}
		w.Handlers[work.Route{Module: id, Name: deployJob}] = func(_ context.Context, j work.Job) (work.Command, error) {
			return func(ctx context.Context, tx *sql.Tx) error {
				err := s.applyJob(ctx, tx, j)
				if errors.Is(err, ErrDenied) {
					return work.ErrRejected
				}
				return err
			}, nil
		}
	}
}

// Work is local and reversible. The lease fence, authorization check, effect
// and success record commit together. No network call occurs in this path.
func (s *Service) applyJob(ctx context.Context, tx *sql.Tx, j work.Job) error {
	a, err := liveMember(ctx, tx, j.Space, j.Subject)
	if err != nil {
		return err
	}
	if a.principal != j.Actor || j.Kind != deployJob {
		return ErrDenied
	}
	p := s.objects[j.Module]
	t, sources, err := s.target(ctx, tx, a, api.ObjectRef{Module: j.Module, ID: j.Target}, p.Deploy)
	if err != nil {
		return err
	}
	if err := original(ctx, tx, j.ID, t, sources); err != nil {
		return err
	}
	if err := p.Apply(ctx, tx, t.Space, t.ID, p.Deploy, j.ID); err != nil {
		return err
	}
	return s.bus.Audit(ctx, tx, j.Trace, p.Deploy, "ok")
}
