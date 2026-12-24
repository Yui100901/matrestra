package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	actions "github.com/Yui100901/matrestra/internal/modules/actions/contract"
	engine "github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// Prevent another command from taking a reserved device during a graph wait.
// A deployment without the scenes module has no reservations.
func (s *Service) CheckReservation(ctx context.Context, tx *sql.Tx, space, node string, o actions.Origin) error {
	if err := s.Bus.Require(ctx, tx, "scenes"); err != nil {
		if errors.Is(err, work.ErrUnavailable) && o.Source != "scene" {
			return nil
		}
		return err
	}
	var owner string
	err := tx.QueryRowContext(ctx, "SELECT invocation FROM scene_locks WHERE space_id=? AND node_id=?", space, node).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) && o.Source != "scene" {
		return nil
	}
	if err != nil {
		return err
	}
	if o.Source != "scene" || o.Parent != owner {
		return access.ErrConflict
	}
	return nil
}

func (s *Service) checked(ctx context.Context, tx *sql.Tx, r *invocation, i int) (bound, error) {
	c, st := r.View.Calls[i], r.Steps[i]
	if r.View.State != "running" || r.View.Reason != "" || c.Deadline <= s.Bus.Now().UnixMilli() {
		return bound{}, access.ErrDenied
	}
	b, err := s.resolve(ctx, tx, r.Space, c.Operation)
	if err != nil {
		return bound{}, err
	}
	if st.Actor != b.Op.Actor || c.BindingRevision != b.Op.View.BindingRevision {
		return bound{}, access.ErrDenied
	}
	if i == 0 {
		grant, err := s.callerGrant(ctx, tx, r, b)
		if err != nil {
			return bound{}, err
		}
		if grant != r.Caller.Grant {
			return bound{}, access.ErrDenied
		}
	} else if st.Parent < 0 || st.Parent >= i || r.View.Calls[st.Parent].ProjectID != b.Op.View.CallerProject || b.Op.View.Source != "FLOW_CALL" {
		return bound{}, access.ErrDenied
	}
	return b, nil
}

func (s *Service) path(ctx context.Context, tx *sql.Tx, r *invocation, i int) (bound, error) {
	b, err := s.checked(ctx, tx, r, i)
	for err == nil && i > 0 {
		i = r.Steps[i].Parent
		_, err = s.checked(ctx, tx, r, i)
	}
	return b, err
}

// CheckPinned also runs when the engine recovers a durable wait.
func (s *Service) CheckPinned(ctx context.Context, tx *sql.Tx, a access.Subject, p engine.Pinned) error {
	r, err := loadRun(ctx, tx, a.Space, p.Cause)
	if err != nil {
		return err
	}
	for i, c := range r.View.Calls {
		if c.ID != p.Invocation || c.State != "computing" || c.Kind != "flow" || r.Steps[i].Actor != a {
			continue
		}
		b, err := s.path(ctx, tx, &r, i)
		if err != nil {
			return err
		}
		if p != r.pinned(i, b.Op.View) {
			return access.ErrDenied
		}
		return nil
	}
	return access.ErrDenied
}

func fingerprint(p actions.Plan) (string, error) {
	data, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return sum(data), nil
}

type queueKey struct{}
type admission struct {
	tx  *sql.Tx
	run *invocation
}

// CheckAction is called on enqueue AND immediately before handing a device
// its command. Require the entire plan, including inputs and connection identity.
func (s *Service) CheckAction(ctx context.Context, tx *sql.Tx, d actions.Dispatch) error {
	if d.Origin.Source != "scene" || d.OperationID == "" {
		return access.ErrDenied
	}
	queued, ok := ctx.Value(queueKey{}).(admission)
	inAdmission := ok && queued.tx == tx && queued.run.Space == d.Plan.Actor.Space && queued.run.View.ID == d.Origin.Parent
	r := queued.run
	if !inAdmission {
		stored, err := loadRun(ctx, tx, d.Plan.Actor.Space, d.Origin.Parent)
		if err != nil {
			return err
		}
		r = &stored
	}
	for i, c := range r.View.Calls {
		if c.State != "running" || r.Steps[i].Actor != d.Plan.Actor {
			continue
		}
		for _, t := range c.Targets {
			if t.ID != d.OperationID || t.State != "queued" || t.NodeID != d.Plan.View.Intent.NodeID || t.Action != d.Plan.View.Intent.Action {
				continue
			}
			digest, err := fingerprint(d.Plan)
			if err != nil {
				return err
			}
			if r.Steps[i].Plans[t.ID] != digest {
				return access.ErrDenied
			}
			if d.Plan.NotAfter != c.Deadline || c.Deadline <= s.Bus.Now().UnixMilli() {
				return access.ErrDenied
			}
			if inAdmission {
				return nil
			}
			_, err = s.path(ctx, tx, r, i)
			return err
		}
	}
	return access.ErrDenied
}
