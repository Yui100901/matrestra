package app

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// RegisterSpaceHooks connects live process state during host startup, before
// the listener or workers start. Static schema hooks come from each Bundle.
func (s *Service) RegisterSpaceHooks(h module.SpaceHooks) {
	s.spaceHooks = append(s.spaceHooks, h)
}

// These operations settle a durable intent, with the owning module still
// responsible for verifying the original space, identity and operation.
func spaceSettlement(action string) bool {
	switch action {
	case "actions.get", "actions.history", "actions.reconcile", "batches.get", "scenes.get", "ai.control.reconcile", "logs.close",
		"services.result", "ssh.collect_result", "ssh.probe_result", "ssh.incident_result", "ssh.directory_result",
		"containers.observed", "ssh.observed", "engine.abandon":
		return true
	}
	return false
}

// These IAM operations remain available even from a stopped space. In
// particular, switching and securing one's own login must remain possible.
func spaceControl(action string) bool {
	switch action {
	case "account.switch", "account.logout", "account.revoke", "account.password", "account.password_skip",
		"authenticator.read", "authenticator.begin", "authenticator.cancel", "authenticator.enable", "authenticator.disable",
		"confirmation.cancel", "confirmation.issue", "impact.issue",
		"authorization.view", "authorization.read", "audit.read", "members.read", "permissions.preview",
		"space.detail", "space.apply":
		return true
	}
	return false
}

// A permanent administrator of each paused target must retain a second,
// active membership with platform.spaces. Check the resulting set together:
// pausing the source of a previous recovery path must not strand that target.
func (s *Service) ensureRecovery(ctx context.Context, tx *sql.Tx, alsoStop string) error {
	stopped, err := s.bus.StoppedSpaces(ctx, tx)
	if err != nil {
		return err
	}
	if alsoStop != "" {
		stopped[alsoStop] = true
	}
	if len(stopped) == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT m.space_id,m.principal_id,r.builtin,
 EXISTS(SELECT 1 FROM role_permissions rp WHERE rp.role_id=r.id AND rp.revision=r.revision
 AND rp.permission='platform.spaces' AND rp.capability_version=?)
 FROM memberships m JOIN principals p ON p.id=m.principal_id
 JOIN role_bindings b ON b.member_id=m.id AND b.space_id=m.space_id
 JOIN roles r ON r.id=b.role_id AND r.space_id=b.space_id
 JOIN binding_scopes sc ON sc.binding_id=b.id
 WHERE m.enabled=1 AND p.enabled=1 AND p.kind='person' AND p.must_change=0
 AND (r.builtin IN ('platform_admin','space_admin') OR (r.builtin='installation_root'
 AND p.id=(SELECT root_principal FROM iam_setup WHERE singleton=1)))
 AND b.revoked_at IS NULL AND b.starts_at<=? AND b.ends_at=0 AND r.state='active'
 AND sc.project='*' AND sc.environment='*' AND sc.node='*' AND sc.object_id='*'`, s.catalog.byID["platform.spaces"].Version, s.bus.Now().UnixMilli())
	if err != nil {
		return err
	}
	defer rows.Close()
	sources := map[string]bool{}
	targets := map[string][]string{}
	for rows.Next() {
		var space, principal, role string
		var platform bool
		if err := rows.Scan(&space, &principal, &role, &platform); err != nil {
			return err
		}
		if !stopped[space] && platform {
			sources[principal] = true
		}
		if stopped[space] && (role == "space_admin" || role == rootBuiltin) {
			targets[space] = append(targets[space], principal)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for target := range stopped {
		covered := false
		for _, p := range targets[target] {
			if sources[p] {
				covered = true
				break
			}
		}
		if !covered {
			return ErrLastAdmin
		}
	}
	return nil
}

func (s *Service) inspectSpace(ctx context.Context, tx *sql.Tx, a identity, id string) (api.SpaceLifecycle, identity, error) {
	var v api.SpaceLifecycle
	space, member, admin, err := s.spaceMembership(ctx, tx, a.principal, id)
	if err != nil {
		return v, identity{}, err
	}
	if !admin {
		return v, identity{}, ErrDenied
	}
	target := a
	target.space, target.member.ID = space, member
	v.ID = id
	if err := tx.QueryRowContext(ctx, `SELECT z.revision,z.id=i.primary_space FROM spaces z JOIN iam_setup i ON i.singleton=1 WHERE z.id=?`, id).Scan(&v.Revision, &v.Primary); err != nil {
		return v, target, err
	}
	v.State, v.ChangedAt, err = s.bus.SpaceState(ctx, tx, id)
	if err != nil {
		return v, target, err
	}
	v.Work, err = s.bus.SpaceWork(ctx, tx, id)
	if err != nil {
		return v, target, err
	}
	now := s.bus.Now().UnixMilli()
	for _, hook := range s.spaceHooks {
		if hook.Inspect == nil {
			continue
		}
		more, err := hook.Inspect(ctx, tx, id, now)
		if err != nil {
			return v, target, err
		}
		v.Work.Running += more.Running
		v.Work.Approvals += more.Approvals
		v.Work.Review += more.Review
		v.Work.Devices += more.Devices
		v.Work.Subscriptions += more.Subscriptions
		v.Work.Plans += more.Plans
		v.Work.Receipts += more.Receipts
	}
	if !v.Primary {
		safe := s.administrators(ctx, tx, id)
		if safe == nil && v.State == work.SpaceActive {
			safe = s.ensureRecovery(ctx, tx, id)
		}
		if safe != nil && !errors.Is(safe, ErrLastAdmin) {
			return v, target, safe
		}
		// A configured future plan is inert while stopped. It is re-evaluated
		// from a new clock boundary when the space is restored.
		blockers := v.Work
		blockers.Plans = 0
		v.CanPause = v.State == work.SpaceActive && safe == nil
		v.CanArchive = v.State == work.SpaceDraining && safe == nil && blockers == (api.SpaceWork{})
		v.CanResume = (v.State == work.SpaceDraining || v.State == work.SpaceArchived) && safe == nil
	}
	mac, err := s.commandMAC(a, impactReview, "space.lifecycle", []any{member, v})
	if err != nil {
		return v, target, err
	}
	v.Stamp = hex.EncodeToString(mac)
	return v, target, nil
}

func (s *Service) SpaceLifecycle(ctx context.Context, in api.SpaceDetailQuery) (api.SpaceLifecycle, error) {
	var out api.SpaceLifecycle
	err := s.view(ctx, "space.lifecycle", "platform.spaces", func(ctx context.Context, tx *sql.Tx, a identity) error {
		var err error
		out, _, err = s.inspectSpace(ctx, tx, a, in.ID)
		return err
	})
	if err != nil {
		return api.SpaceLifecycle{}, err
	}
	return out, nil
}

func (s *Service) transition(ctx context.Context, tx *sql.Tx, a identity, in api.SpaceTransition) (api.SpaceImpact, identity, error) {
	v, target, err := s.inspectSpace(ctx, tx, a, in.ID)
	if err != nil {
		return api.SpaceImpact{}, target, err
	}
	if v.Primary {
		return api.SpaceImpact{}, target, ErrDenied
	}
	if v.Stamp != in.Stamp {
		return api.SpaceImpact{}, target, ErrConflict
	}
	out := api.SpaceImpact{Before: v, Action: in.Action}
	switch in.Action {
	case "pause":
		if !v.CanPause {
			return out, target, ErrLastAdmin
		}
		out.After = work.SpaceDraining
	case "resume":
		if !v.CanResume {
			return out, target, ErrConflict
		}
		out.After = work.SpaceActive
	case "archive":
		if !v.CanArchive {
			return out, target, ErrConflict
		}
		out.After = work.SpaceArchived
	default:
		return out, target, ErrInvalid
	}
	return out, target, nil
}

func (s *Service) SpacePreview(ctx context.Context, in api.SpaceTransition) (api.SpaceImpact, error) {
	var out api.SpaceImpact
	err := s.view(ctx, "space.preview", "platform.spaces", func(ctx context.Context, tx *sql.Tx, a identity) error {
		var err error
		out, _, err = s.transition(ctx, tx, a, in)
		return err
	})
	if err != nil {
		return api.SpaceImpact{}, err
	}
	return out, nil
}

func (s *Service) SpaceReview(ctx context.Context, in api.SpaceTransitionReview) (api.Ticket, error) {
	return s.Confirm(ctx, in.Proof, "space.transition", "platform.spaces", func(ctx context.Context, tx *sql.Tx, _ access.Subject) (any, error) {
		a, err := s.current(ctx, tx)
		if err != nil {
			return nil, err
		}
		impact, target, err := s.transition(ctx, tx, a, in.Change)
		if err != nil {
			return nil, err
		}
		return impact, s.bus.Audit(ctx, tx, target.trace(in.Change.ID), "space."+impact.Action+".review", "ok")
	})
}

func (s *Service) SpaceApply(ctx context.Context, in api.SpaceTransitionApply) (api.SpaceLifecycle, error) {
	var out api.SpaceLifecycle
	err := s.run(ctx, "space.apply", "platform.spaces", func(ctx context.Context, tx *sql.Tx, a identity) error {
		id := in.Change.ID
		impact, target, err := s.transition(ctx, tx, a, in.Change)
		if err != nil {
			return err
		}
		if err = s.Consume(ctx, tx, in.Token, "space.transition", impact); err != nil {
			return err
		}
		if err = s.bus.SetSpaceState(ctx, tx, id, impact.After); err != nil {
			return err
		}
		now := s.bus.Now().UnixMilli()
		for _, hook := range s.spaceHooks {
			fn := hook.Pause
			if impact.After == work.SpaceActive {
				fn = hook.Resume
			}
			if impact.After != work.SpaceArchived && fn != nil {
				if err := fn(ctx, tx, id, now); err != nil {
					return err
				}
			}
		}
		if err = bump(ctx, tx, id); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM iam_confirmations WHERE session_id IN (
   SELECT t.id FROM sessions t JOIN memberships m ON m.id=t.member_id WHERE m.space_id=?)`, id); err != nil {
			return err
		}
		if err = s.bus.Audit(ctx, tx, target.trace(id), "space."+impact.Action, "ok"); err != nil {
			return err
		}
		a, err = s.current(ctx, tx)
		if err != nil {
			return err
		}
		out, _, err = s.inspectSpace(ctx, tx, a, id)
		return err
	})
	if err != nil {
		return api.SpaceLifecycle{}, err
	}
	return out, nil
}
