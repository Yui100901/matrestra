package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"

	"github.com/Yui100901/matrestra/api"
	actions "github.com/Yui100901/matrestra/internal/modules/actions/contract"
	"github.com/Yui100901/matrestra/internal/modules/scenes/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/fields"
)

func (s *Service) prepare(ctx context.Context, tx *sql.Tx, r *invocation, i int, b bound, plans map[string]actions.Plan) error {
	c, st, o := &r.View.Calls[i], &r.Steps[i], b.Op.View
	if c.State == "skipped" {
		return nil
	}
	if c.State != "ready" {
		return access.ErrConflict
	}
	now := s.Bus.Now().UnixMilli()
	remaining := c.Deadline - now
	if remaining <= 0 {
		return access.ErrConflict
	}
	c.State = "running"
	var data map[string]json.RawMessage
	source := st.Inputs
	if o.Kind == "flow" {
		source = c.OutputsJSON
	}
	if err := json.Unmarshal([]byte(source), &data); err != nil {
		return err
	}
	st.Inputs = ""
	st.Plans = map[string]string{}
	for j := range c.Targets {
		t := &c.Targets[j]
		k := slices.IndexFunc(o.Effects, func(e api.SceneEffect) bool { return e.Role == t.Role && e.Action == t.Action })
		if k < 0 {
			return access.ErrDenied
		}
		effect := o.Effects[k]
		if o.Kind == "flow" && !slices.Contains(st.Selected, effect.End) {
			t.State, t.Reason = "skipped", "branch"
			continue
		}
		n := b.Facts.Resources[t.NodeID]
		spec, ok := action(n, effect.Action)
		if !ok {
			return access.ErrDenied
		}
		inputs, ok := domain.Map(effect.Inputs, data, spec.Inputs)
		if !ok {
			return access.ErrInvalid
		}
		intent := api.ActionIntent{NodeID: n.ID, NodeRevision: n.Revision, Capability: n.Version, Action: t.Action, InputsJSON: inputs, TimeoutSeconds: (remaining + 999) / 1000}
		p, reason, err := s.Actions.Inspect(ctx, tx, st.Actor, intent)
		if err != nil {
			return err
		}
		switch reason {
		case "offline":
			t.State, t.Reason, t.FinishedAt = "skipped", "offline", now
			continue
		case "":
		case "invalid":
			return access.ErrInvalid
		case "changed", "route":
			return access.ErrConflict
		default:
			return access.ErrDenied
		}
		free, err := s.Actions.Available(ctx, tx, r.Space, n.ID)
		if err != nil {
			return err
		}
		if !free {
			return access.ErrConflict
		}
		p.NotAfter = c.Deadline
		p.View.ID = t.ID
		plans[t.ID] = p
		st.Plans[t.ID], err = fingerprint(p)
		if err != nil {
			return err
		}
		t.State = "queued"
	}
	return nil
}

func (s *Service) release(ctx context.Context, tx *sql.Tx, r *invocation, live []bound) error {
	plans := map[string]actions.Plan{}
	for i, b := range live {
		if err := s.prepare(ctx, tx, r, i, b, plans); err != nil {
			return err
		}
	}
	if err := save(ctx, tx, r, s.Bus.Now().UnixMilli()+1000); err != nil {
		return err
	}
	// All bindings were checked in this writer transaction. Share that
	// decision only while queueing its frozen plans. Device extraction
	// occurs in another transaction and always resolves live policy.
	ctx = context.WithValue(ctx, queueKey{}, admission{tx: tx, run: r})
	for i := range r.View.Calls {
		c := &r.View.Calls[i]
		for j := range c.Targets {
			t := &c.Targets[j]
			if t.State != "queued" {
				continue
			}
			d, err := s.Actions.SubmitReserved(ctx, tx, plans[t.ID], r.origin(), t.ID, t.ID)
			if err != nil {
				return err
			}
			project(t, d)
			if err := s.Bus.Audit(ctx, tx, r.trace(t.ID), "scenes.target", "ok"); err != nil {
				return err
			}
		}
	}
	return s.finish(ctx, tx, r)
}

func project(t *api.SceneTarget, d api.DeviceAction) {
	t.State, t.Reason = d.State, d.Reason
	t.SentAt, t.ReceivedAt, t.FinishedAt = d.SentAt, d.ReceivedAt, d.FinishedAt
	t.Confirmation, t.ConfirmedAt = d.Confirmation, d.ConfirmedAt
	t.LateOutcome, t.Finding = d.LateOutcome, d.Finding
}

func selectedOutputs(raw string, specs []api.FieldSpec) (string, bool) {
	data := map[string]json.RawMessage{}
	if raw != "" && json.Unmarshal([]byte(raw), &data) != nil {
		return "", false
	}
	filtered := map[string]json.RawMessage{}
	for _, spec := range specs {
		if value, ok := data[spec.Key]; ok {
			filtered[spec.Key] = value
		}
	}
	result, err := json.Marshal(filtered)
	return string(result), err == nil && fields.Values(specs, result)
}

// Refresh receipts without starting work. An uncertain outcome is never
// converted to success by a late report. Keep all reconciliations visible.
func (s *Service) receipts(ctx context.Context, tx *sql.Tx, r *invocation, withdraw bool) error {
	for i := range r.View.Calls {
		c := &r.View.Calls[i]
		for j := range c.Targets {
			t := &c.Targets[j]
			if _, ok := r.Steps[i].Plans[t.ID]; !ok {
				continue
			}
			if withdraw && t.State == "queued" {
				if err := s.Actions.Withdraw(ctx, tx, r.Space, t.ID, r.origin()); err != nil {
					return err
				}
			}
			d, err := s.Actions.Status(ctx, tx, r.Space, t.ID, r.origin())
			if err != nil {
				return err
			}
			project(t, d)
			if c.Kind == "action" && d.State == "succeeded" {
				op, err := loadOperation(ctx, tx, r.Space, c.Operation)
				if err != nil {
					return err
				}
				values, ok := selectedOutputs(d.OutputsJSON, op.View.Outputs)
				if ok {
					c.OutputsJSON = values
				} else {
					c.Reason = "output"
				}
			}
		}
	}
	return nil
}
