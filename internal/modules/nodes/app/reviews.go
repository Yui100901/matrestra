package app

import (
	"context"
	"database/sql"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/tasklist"
)

func (s *Service) FreezeReviews(ctx context.Context, q api.ReviewQuery) (api.ReviewPage, error) {
	var out api.ReviewPage
	err := s.Run(ctx, "nodes.groups.reviews", "nodes.approve", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := s.ScopeFilter(ctx, tx, "nodes.read")
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT s.id,s.group_id,s.frozen,s.requester FROM node_snapshots s JOIN node_groups g
 ON g.space_id=s.space_id AND g.id=s.group_id AND g.revision=s.revision
 WHERE s.space_id=? AND g.retired=0 AND s.reviewer IS NULL AND s.cancelled_at IS NULL
 ORDER BY s.created_at DESC,s.id DESC`, a.Space)
		if err != nil {
			return err
		}
		var check func(snapshot) error
		var raw, owner []byte
		out, err = tasklist.Reviews(q, rows, func(id, group string) (api.ReviewTask, error) {
			x, err := decodeSnapshot(raw, owner, nil, 0)
			if err != nil {
				return api.ReviewTask{}, err
			}
			f := x.Frozen
			if !x.eligible(a, id, true) || f.Group.ID != group {
				return api.ReviewTask{}, access.ErrDenied
			}
			// Do not load any target data for an empty or self-only inbox.
			if check == nil {
				check, err = s.freezeChecks(ctx, tx, a.Space, allow)
				if err != nil {
					return api.ReviewTask{}, err
				}
			}
			if err := check(x); err != nil {
				return api.ReviewTask{}, err
			}
			return api.ReviewTask{ID: f.ID, Object: f.Group.ID, Name: f.Group.Name, Kind: "freeze", CreatedAt: f.CreatedAt, CanApprove: true}, nil
		}, &raw, &owner)
		return err
	})
	if err != nil {
		return api.ReviewPage{}, err
	}
	return out, nil
}

// Freeze requests have no expiry. Read current group membership and pinned
// schemas once per transaction, without loading endpoints. Recheck each
// distinct recorded subject, never reuse a decision about a group or node.
func (s *Service) freezeChecks(ctx context.Context, tx *sql.Tx, space string, read access.Filter) (func(snapshot) error, error) {
	list, err := groups(ctx, tx, space, "", read)
	if err != nil {
		return nil, err
	}
	visible := make(map[string]api.NodeGroup, len(list))
	for _, g := range list {
		visible[g.ID] = g
	}
	inventory, err := ObservationInventory(ctx, tx, space)
	if err != nil {
		return nil, err
	}
	nodes := make(map[string]api.NodeDetail, len(inventory))
	for _, n := range inventory {
		nodes[n.ID] = n
	}
	resolve := func(id string) (api.NodeDetail, error) {
		n, ok := nodes[id]
		if !ok {
			return api.NodeDetail{}, access.ErrDenied
		}
		return n, nil
	}
	type grant struct {
		allow access.Filter
		err   error
	}
	owners := map[access.Subject]grant{}
	return func(x snapshot) error {
		f := x.Frozen
		live, ok := visible[f.Group.ID]
		if !ok || !sameGroup(live, f.Group) {
			return access.ErrDenied
		}
		manage, ok := owners[x.Owner]
		if !ok {
			manage.allow, manage.err = s.Recheck(ctx, tx, x.Owner, "nodes.groups", "nodes.manage")
			owners[x.Owner] = manage
		}
		if manage.err != nil {
			return manage.err
		}
		high, err := checkTargets(live, manage.allow, resolve)
		if err != nil {
			return err
		}
		if !slices.Equal(high, f.HighRisk) {
			return access.ErrConflict
		}
		return nil
	}, nil
}

// FreezeDetail reaches pending snapshots older than the 100-item group history
// without making a snapshot identifier an authorization capability.
func (s *Service) FreezeDetail(ctx context.Context, ref api.FreezeRef) (api.FrozenGroup, error) {
	var out api.FrozenGroup
	err := s.Run(ctx, "nodes.groups.freeze_detail", "nodes.approve", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		x, err := s.inspectSnapshot(ctx, tx, a, ref.ID, true)
		if err != nil {
			return err
		}
		out = x.Frozen
		return nil
	})
	if err != nil {
		return api.FrozenGroup{}, err
	}
	return out, nil
}
