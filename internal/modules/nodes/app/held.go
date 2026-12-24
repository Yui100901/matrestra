package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// HeldTarget rechecks a previously frozen member without expanding the
// current group. RequireTargets validates the whole revision at submission.
// An addition during a run cannot join it, and a removal cannot be ignored.
func (s *Service) HeldTarget(ctx context.Context, tx *sql.Tx, a access.Subject, snapshotID string, n api.Node) (string, error) {
	x, err := loadSnapshot(tx.QueryRowContext(ctx, `SELECT frozen,requester,reviewer,coalesce(approved_at,0) FROM node_snapshots WHERE space_id=? AND id=?`, a.Space, snapshotID))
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
	err = tx.QueryRowContext(ctx, `SELECT m.scene_role FROM node_members m JOIN node_groups g ON m.space_id=g.space_id AND m.group_id=g.id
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
	sc := contract.Scope(n)
	stamp, err := s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: "nodes.groups"}, access.ObjectCheck{Point: "nodes.read", Target: sc}, access.ObjectCheck{Point: "nodes.manage", Target: sc})
	if err != nil {
		return "", err
	}
	if len(f.HighRisk) == 0 {
		return stamp, nil
	}
	if x.Reviewer == nil || x.Reviewer.Person == a.Person || x.Reviewer.Principal == a.Principal || x.Reviewer.Space != a.Space {
		return "", access.ErrDenied
	}
	if err := s.BackgroundSpace(ctx, tx, *x.Reviewer, "nodes.approve"); err != nil {
		return "", err
	}
	approve, err := s.GrantStamp(ctx, tx, *x.Reviewer, access.ObjectCheck{Point: "nodes.approve"}, access.ObjectCheck{Point: "nodes.read", Target: sc})
	if err != nil {
		return "", err
	}
	return stamp + "." + approve, nil
}
