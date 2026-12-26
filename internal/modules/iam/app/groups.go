package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"slices"

	"github.com/Yui100901/matrestra/api"
)

// Existing clients can still issue direct group commands. The console binds
// its confirmation to the exact payload, actor and current impact in mutate.
func groupPlan(confirmation *api.GroupConfirmation, change api.RoleChange) *changePlan {
	if confirmation == nil {
		return nil
	}
	change.Revision = confirmation.SpaceRevision
	return &changePlan{input: api.ConfirmChange{
		Change: change, Token: confirmation.Token, ExpiresAt: confirmation.ExpiresAt,
	}}
}

func (s *Service) SubmitGroup(ctx context.Context, in api.CreateGroupRequest) (api.GrantGroup, error) {
	return s.createGroup(ctx, in.GroupCreate, groupPlan(in.Confirmation, api.RoleChange{CreateGroup: &in.GroupCreate}))
}

func (s *Service) SubmitGroupUpdate(ctx context.Context, in api.UpdateGroupRequest) (api.GrantGroup, error) {
	return s.updateGroup(ctx, in.GroupUpdate, groupPlan(in.Confirmation, api.RoleChange{UpdateGroup: &in.GroupUpdate}))
}

func (s *Service) CreateGroup(ctx context.Context, in api.GroupCreate) (api.GrantGroup, error) {
	return s.createGroup(ctx, in, nil)
}

func (s *Service) createGroup(ctx context.Context, in api.GroupCreate, plan *changePlan) (api.GrantGroup, error) {
	var out api.GrantGroup
	err := s.mutate(ctx, plan, "group.create", "iam.bindings", func(ctx context.Context, tx *sql.Tx, a identity) error {
		if !name(in.Name) {
			return ErrInvalid
		}
		if err := validateSelection(in.GroupSelection); err != nil {
			return err
		}
		var err error
		in.StartsAt, err = interval(s.bus.Now().UnixMilli(), in.StartsAt, in.EndsAt)
		if err != nil {
			return err
		}
		g := api.GrantGroup{ID: rand.Text(), Revision: 1, OwnerID: a.member.ID, GroupCreate: in}
		r, err := readRole(ctx, tx, a.space.ID, g.RoleID)
		if err != nil {
			return err
		}
		if r.Revision != g.RoleRevision {
			return ErrConflict
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO iam_grant_groups(id,space_id,name,owner_id,role_id,starts_at,ends_at)
 VALUES(?,?,?,?,?,?,?) ON CONFLICT(space_id,name) DO NOTHING`, g.ID, a.space.ID, g.Name, g.OwnerID, r.ID, g.StartsAt, g.EndsAt)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return ErrConflict
		}
		out, err = s.applyGroup(ctx, tx, a, g, r, nil, true, "group.create")
		return err
	})
	if err != nil {
		return api.GrantGroup{}, err
	}
	return out, nil
}

func (s *Service) UpdateGroup(ctx context.Context, in api.GroupUpdate) (api.GrantGroup, error) {
	return s.updateGroup(ctx, in, nil)
}

func (s *Service) updateGroup(ctx context.Context, in api.GroupUpdate, plan *changePlan) (api.GrantGroup, error) {
	var out api.GrantGroup
	err := s.mutate(ctx, plan, "group.update", "iam.bindings", func(ctx context.Context, tx *sql.Tx, a identity) error {
		if err := validateSelection(in.GroupSelection); err != nil {
			return err
		}
		g, links, err := readGroup(ctx, tx, a.space.ID, in.ID)
		if err != nil {
			return err
		}
		if g.Revision != in.Revision || g.RoleRevision != in.RoleRevision {
			return ErrConflict
		}
		r, err := readRole(ctx, tx, a.space.ID, g.RoleID)
		if err != nil {
			return err
		}
		// An editor with narrower limits must not replace an existing
		// out-of-bounds group with a new set of recipients or targets.
		if g.OwnerID != a.member.ID {
			if err := s.coversGrant(ctx, tx, a, r, groupGrant(g)); err != nil {
				return err
			}
		}
		replace := scopesChanged(g.Scopes, in.Scopes)
		g.GroupSelection = in.GroupSelection
		res, err := tx.ExecContext(ctx, "UPDATE iam_grant_groups SET revision=revision+1 WHERE space_id=? AND id=? AND revision=?", a.space.ID, g.ID, g.Revision)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return ErrConflict
		}
		out, err = s.applyGroup(ctx, tx, a, g, r, links, replace, "group.update")
		return err
	})
	if err != nil {
		return api.GrantGroup{}, err
	}
	return out, nil
}

func scopesChanged(old, next []api.Scope) bool {
	return len(old) != len(next) || slices.ContainsFunc(next, func(sc api.Scope) bool { return !slices.Contains(old, sc) })
}

func groupGrant(g api.GrantGroup) api.Grant {
	return api.Grant{RoleID: g.RoleID, RoleRevision: g.RoleRevision, StartsAt: g.StartsAt, EndsAt: g.EndsAt, Scopes: g.Scopes}
}

// Changing a scope set replaces the affected bindings. Membership-only
// changes retain the IDs of unaffected grants. Pure removals remain possible
// after the owner's delegation expires or the role is deactivated.
func (s *Service) applyGroup(ctx context.Context, tx *sql.Tx, a identity, g api.GrantGroup, r api.Role, links map[string]string, replace bool, action string) (api.GrantGroup, error) {
	var zero api.GrantGroup
	in := groupGrant(g)
	adding := replace || slices.ContainsFunc(g.MemberIDs, func(id string) bool { return links[id] == "" })
	if adding {
		if r.State != "active" || g.EndsAt != 0 && g.EndsAt <= s.bus.Now().UnixMilli() {
			return zero, ErrConflict
		}
		if err := s.compatible(ctx, tx, r); err != nil {
			return zero, err
		}
		if err := s.validatePoints(ctx, tx, a, r.Permissions); err != nil {
			return zero, err
		}
		if err := s.coversGrant(ctx, tx, a, r, in); err != nil {
			return zero, err
		}
		issuer, err := s.groupOwner(ctx, tx, a.space.ID, g.OwnerID, r, in)
		if err != nil {
			return zero, err
		}
		if err := s.groupTargets(ctx, tx, a.space.ID, r, in.Scopes); err != nil {
			return zero, err
		}
		for _, id := range g.MemberIDs {
			target, err := targetMember(ctx, tx, a, id)
			if err != nil {
				return zero, err
			}
			if !target.enabled || target.self(a) || target.self(issuer) {
				return zero, ErrDenied
			}
		}
	}
	for member, binding := range links {
		if replace || !slices.Contains(g.MemberIDs, member) {
			if err := s.retire(ctx, tx, a, binding); err != nil {
				return zero, err
			}
		}
	}
	if replace {
		if err := writeGroupScopes(ctx, tx, g); err != nil {
			return zero, err
		}
	}
	for _, id := range g.MemberIDs {
		if !replace && links[id] != "" {
			continue
		}
		in.MemberID = id
		if _, err := s.grant(ctx, tx, a, in, g.ID); err != nil {
			return zero, err
		}
	}
	if err := bump(ctx, tx, a.space.ID); err != nil {
		return zero, err
	}
	if err := s.bus.Audit(ctx, tx, a.trace(g.ID), action, "ok"); err != nil {
		return zero, err
	}
	out, _, err := readGroup(ctx, tx, a.space.ID, g.ID)
	return out, err
}
