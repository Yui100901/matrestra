package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

func (s *Service) Freeze(ctx context.Context, g api.NodeGroup) (api.FrozenGroup, error) {
	var out api.FrozenGroup
	err := s.Run(ctx, "nodes.groups.freeze", "nodes.groups", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := s.ScopeFilter(ctx, tx, "nodes.manage")
		if err != nil {
			return err
		}
		current, err := group(ctx, tx, a.Space, g.ID, allow)
		if err != nil {
			return err
		}
		if g.Description == nil {
			g.Description = current.Description
		}
		if !sameGroup(current, canonical(g)) || len(current.Members) == 0 {
			return access.ErrConflict
		}
		high, err := targets(ctx, tx, a.Space, current, allow)
		if err != nil {
			return err
		}
		out = api.FrozenGroup{ID: rand.Text(), Group: current, HighRisk: high, CreatedAt: s.Bus.Now().UnixMilli()}
		raw, err := json.Marshal(out)
		if err != nil {
			return err
		}
		actor, err := json.Marshal(a)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO node_snapshots(space_id,id,group_id,revision,frozen,requester,created_at)
 VALUES(?,?,?,?,?,?,?)`, a.Space, out.ID, g.ID, g.Revision, raw, actor, out.CreatedAt)
		if err != nil {
			return err
		}
		out.Mine = true
		return s.Audit(ctx, tx, a, "nodes.groups.freeze", out.ID)
	})
	if err != nil {
		return api.FrozenGroup{}, err
	}
	return out, nil
}

type snapshot struct {
	Frozen   api.FrozenGroup
	Owner    access.Subject
	Reviewer *access.Subject
}

func loadSnapshot(row interface{ Scan(...any) error }) (snapshot, error) {
	var x snapshot
	var raw, owner, reviewer []byte
	var at int64
	err := row.Scan(&raw, &owner, &reviewer, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return x, access.ErrDenied
	}
	if err != nil {
		return x, err
	}
	return decodeSnapshot(raw, owner, reviewer, at)
}

func decodeSnapshot(raw, owner, reviewer []byte, at int64) (snapshot, error) {
	var x snapshot
	if err := json.Unmarshal(raw, &x.Frozen); err != nil {
		return x, err
	}
	if err := json.Unmarshal(owner, &x.Owner); err != nil {
		return x, err
	}
	if reviewer != nil {
		if err := json.Unmarshal(reviewer, &x.Reviewer); err != nil {
			return x, err
		}
		x.Frozen.ApprovedAt = at
	}
	return x, nil
}

// Show the latest matching requests only. This list is informational;
// the execution boundary always reloads the exact snapshot by ID.
func (s *Service) Snapshots(ctx context.Context, ref api.NodeRef) ([]api.FrozenGroup, error) {
	out := []api.FrozenGroup{}
	err := s.LocalRead(ctx, "nodes.groups.snapshots", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		canReview := s.Check(ctx, tx, "nodes.approve")
		if canReview != nil {
			if !errors.Is(canReview, access.ErrDenied) {
				return canReview
			}
			if err := s.Check(ctx, tx, "nodes.groups"); err != nil {
				return err
			}
		}
		allow, err := s.ScopeFilter(ctx, tx, "nodes.read")
		if err != nil {
			return err
		}
		current, err := group(ctx, tx, a.Space, ref.ID, allow)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT frozen,requester,reviewer,coalesce(approved_at,0) FROM node_snapshots
 WHERE space_id=? AND group_id=? AND revision=? AND cancelled_at IS NULL ORDER BY created_at DESC,id LIMIT 100`, a.Space, ref.ID, current.Revision)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			x, err := loadSnapshot(rows)
			if err != nil {
				return err
			}
			x.Frozen.Mine = x.Owner.Person == a.Person
			if sameGroup(current, x.Frozen.Group) && (x.Frozen.Mine || canReview == nil) {
				out = append(out, x.Frozen)
			}
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (x snapshot) eligible(a access.Subject, id string, review bool) bool {
	if x.Owner.Space != a.Space || x.Frozen.ID != id || a.Person == "" {
		return false
	}
	if review {
		return x.Owner.Person != a.Person && x.Owner.Principal != a.Principal &&
			x.Reviewer == nil && len(x.Frozen.HighRisk) > 0
	}
	return x.Owner == a
}

func activeSnapshot(ctx context.Context, tx *sql.Tx, space, id string) (snapshot, error) {
	return loadSnapshot(store.Repeated(tx).QueryRowContext(ctx, `SELECT frozen,requester,reviewer,coalesce(approved_at,0)
 FROM node_snapshots WHERE space_id=? AND id=? AND cancelled_at IS NULL`, space, id))
}

func (s *Service) inspectSnapshot(ctx context.Context, tx *sql.Tx, a access.Subject, id string, review bool) (snapshot, error) {
	x, err := activeSnapshot(ctx, tx, a.Space, id)
	if err != nil {
		return x, err
	}
	if !x.eligible(a, id, review) {
		return x, access.ErrDenied
	}
	allow, err := s.ScopeFilter(ctx, tx, "nodes.read")
	if err != nil {
		return x, err
	}
	f := x.Frozen
	live, err := group(ctx, tx, a.Space, f.Group.ID, allow)
	if err != nil {
		return x, err
	}
	if !sameGroup(live, f.Group) {
		return x, access.ErrConflict
	}
	manage, err := s.Recheck(ctx, tx, x.Owner, "nodes.groups", "nodes.manage")
	if err != nil {
		return x, err
	}
	high, err := targets(ctx, tx, a.Space, live, manage)
	if err != nil {
		return x, err
	}
	if !slices.Equal(high, f.HighRisk) {
		return x, access.ErrConflict
	}
	if !review && len(high) > 0 {
		if x.Reviewer == nil || x.Reviewer.Person == x.Owner.Person || x.Reviewer.Principal == x.Owner.Principal {
			return x, access.ErrDenied
		}
		read, err := s.Recheck(ctx, tx, *x.Reviewer, "nodes.approve", "nodes.read")
		if err != nil {
			return x, err
		}
		if _, err := group(ctx, tx, a.Space, f.Group.ID, read); err != nil {
			return x, err
		}
	}
	return x, nil
}

func (s *Service) ApprovalReview(ctx context.Context, in api.FreezeReview) (api.Ticket, error) {
	// Reject stale, unauthorized and self approvals before checking a
	// credential. Confirmation and commit each inspect the snapshot again.
	if _, err := s.FreezeDetail(ctx, api.FreezeRef{ID: in.ID}); err != nil {
		return api.Ticket{}, err
	}
	return s.Confirm(ctx, in.Proof, "nodes.groups.approve", "nodes.approve", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.inspectSnapshot(ctx, tx, a, in.ID, true)
	})
}

func (s *Service) Approve(ctx context.Context, in api.ApproveGroup) error {
	return s.Run(ctx, "nodes.groups.approve", "nodes.approve", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		x, err := s.inspectSnapshot(ctx, tx, a, in.ID, true)
		if err != nil {
			return err
		}
		if err := s.Consume(ctx, tx, in.Token, "nodes.groups.approve", x); err != nil {
			return err
		}
		reviewer, err := json.Marshal(a)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE node_snapshots SET reviewer=?,approved_at=? WHERE space_id=? AND id=? AND reviewer IS NULL AND cancelled_at IS NULL", reviewer, s.Bus.Now().UnixMilli(), a.Space, in.ID)
		if err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "nodes.groups.approve", in.ID)
	})
}

// Validate checks target eligibility only. It never grants action, transport
// or license permissions. A future dispatcher must call RequireTargets within
// its own effect transaction instead of trusting a previous validation.
func (s *Service) Validate(ctx context.Context, in api.FreezeRef) (api.FrozenGroup, error) {
	var out api.FrozenGroup
	err := s.Run(ctx, "nodes.groups.validate", "nodes.groups", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		v, err := s.RequireTargets(ctx, tx, a, in.ID)
		if err == nil {
			out = v
		}
		return err
	})
	return out, err
}
func (s *Service) RequireTargets(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (api.FrozenGroup, error) {
	x, err := s.inspectSnapshot(ctx, tx, a, id, false)
	if err != nil {
		return api.FrozenGroup{}, err
	}
	x.Frozen.Mine = true
	return x.Frozen, nil
}
