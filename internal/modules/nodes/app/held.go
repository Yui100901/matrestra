package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

// HeldTarget rechecks a previously frozen member without expanding the
// current group. RequireTargets validates the whole revision at submission.
// An addition during a run cannot join it, and a removal cannot be ignored.
func (s *Service) HeldTarget(ctx context.Context, tx *sql.Tx, a access.Subject, snapshotID string, n api.Node) (string, error) {
	x, err := loadSnapshot(store.Repeated(tx).QueryRowContext(ctx, `SELECT frozen,requester,reviewer,coalesce(approved_at,0) FROM node_snapshots WHERE space_id=? AND id=?`, a.Space, snapshotID))
	if err != nil {
		return "", err
	}
	f := x.Frozen
	if x.Owner != a || a.Person == "" || f.ID != snapshotID || n.Retired {
		return "", access.ErrDenied
	}
	i := slices.IndexFunc(f.Group.Members, func(v api.NodePlacement) bool { return v.ID == n.ID })
	if i < 0 || f.Group.Members[i].Revision != n.Revision {
		return "", access.ErrConflict
	}
	var role string
	err = store.Repeated(tx).QueryRowContext(ctx, `SELECT m.scene_role FROM node_members m JOIN node_groups g ON m.space_id=g.space_id AND m.group_id=g.id
 WHERE m.space_id=? AND m.group_id=? AND m.node_id=? AND g.retired=0`, a.Space, f.Group.ID, n.ID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", access.ErrDenied
	}
	if err != nil {
		return "", err
	}
	if role != f.Group.Members[i].SceneRole {
		return "", access.ErrConflict
	}
	owner, reviewer, err := s.lookups(ctx, tx, x)
	if err != nil {
		return "", err
	}
	return stamp(tx, owner, reviewer, contract.Scope(n))
}

// PreflightTargets validates the full snapshot once in this writer. Unlike
// HeldTarget it is only for preflight and cannot authorize a delayed send.
func (s *Service) PreflightTargets(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (api.FrozenGroup, func(api.Node) (string, error), error) {
	x, err := s.inspectSnapshot(ctx, tx, a, id, false)
	if err != nil {
		return api.FrozenGroup{}, nil, err
	}
	owner, reviewer, err := s.lookups(ctx, tx, x)
	if err != nil {
		return api.FrozenGroup{}, nil, err
	}
	revisions := make(map[string]int64, len(x.Frozen.Group.Members))
	for _, m := range x.Frozen.Group.Members {
		revisions[m.ID] = m.Revision
	}
	return x.Frozen, func(n api.Node) (string, error) {
		if rev, ok := revisions[n.ID]; !ok || n.Retired || rev != n.Revision {
			return "", access.ErrConflict
		}
		return stamp(tx, owner, reviewer, contract.Scope(n))
	}, nil
}

func (s *Service) lookups(ctx context.Context, tx *sql.Tx, x snapshot) (access.GrantLookup, access.GrantLookup, error) {
	a := x.Owner
	owner, err := s.GrantLookup(ctx, tx, a)
	if err != nil {
		return nil, nil, err
	}
	if len(x.Frozen.HighRisk) == 0 {
		return owner, nil, nil
	}
	if x.Reviewer == nil || x.Reviewer.Person == a.Person || x.Reviewer.Principal == a.Principal || x.Reviewer.Space != a.Space {
		return nil, nil, access.ErrDenied
	}
	if err := s.BackgroundSpace(ctx, tx, *x.Reviewer, "nodes.approve"); err != nil {
		return nil, nil, err
	}
	reviewer, err := s.GrantLookup(ctx, tx, *x.Reviewer)
	return owner, reviewer, err
}

// CheckFrozen is the sessionless counterpart to RequireTargets for an
// already approved fixed plan. Check the entire source revision, including
// excluded members. No new member can be introduced by the scheduler.
func (s *Service) CheckFrozen(ctx context.Context, tx *sql.Tx, a access.Subject, id string) error {
	x, err := loadSnapshot(tx.QueryRowContext(ctx, `SELECT frozen,requester,reviewer,coalesce(approved_at,0) FROM node_snapshots WHERE space_id=? AND id=?`, a.Space, id))
	if err != nil {
		return err
	}
	if x.Owner != a || a.Person == "" || x.Frozen.ID != id {
		return access.ErrDenied
	}
	owner, reviewer, err := s.lookups(ctx, tx, x)
	if err != nil {
		return err
	}
	live, err := group(ctx, tx, a.Space, x.Frozen.Group.ID, func(sc api.Scope) bool {
		_, err := stamp(tx, owner, reviewer, sc)
		return err == nil
	})
	if err != nil {
		return err
	}
	if !sameGroup(live, x.Frozen.Group) {
		return access.ErrConflict
	}
	return nil
}

func stamp(tx *sql.Tx, owner, reviewer access.GrantLookup, sc api.Scope) (string, error) {
	value, err := owner(tx, access.ObjectCheck{Point: "nodes.groups"}, access.ObjectCheck{Point: "nodes.read", Target: sc}, access.ObjectCheck{Point: "nodes.manage", Target: sc})
	if err != nil || reviewer == nil {
		return value, err
	}
	approval, err := reviewer(tx, access.ObjectCheck{Point: "nodes.approve"}, access.ObjectCheck{Point: "nodes.read", Target: sc})
	if err != nil {
		return "", err
	}
	return value + "." + approval, nil
}
