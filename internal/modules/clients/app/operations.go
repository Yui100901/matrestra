package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/fields"
	"github.com/Yui100901/matrestra/protocol/control"
)

func (s *Service) readScope(ctx context.Context, bearer string, read func(*sql.Tx, Access) error) error {
	tx, err := s.Bus.DB.Read().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	v, err := s.Access(ctx, tx, bearer)
	if err != nil {
		return err
	}
	return read(tx, v)
}

func field(f api.FieldSpec) control.Field {
	return control.Field{Key: f.Key, Type: f.Type, Required: f.Required, Unit: f.Unit, Minimum: f.Minimum, Maximum: f.Maximum, MaxLength: f.MaxLength, Choices: f.Choices}
}

func (s *Service) Catalog(ctx context.Context, bearer, instance string) (control.Catalog, error) {
	out := control.Catalog{InstanceID: instance, Operations: []control.Operation{}}
	err := s.readScope(ctx, bearer, func(_ *sql.Tx, v Access) error {
		if v.Scope.InstanceID != instance {
			return access.ErrDenied
		}
		for i, o := range v.Exposure.Operations {
			g := v.Scope.Operations[i]
			item := control.Operation{Key: g.Key, Version: g.Version, Name: o.Name, TimeoutSeconds: min(v.Scope.TimeoutSeconds, o.TimeoutSeconds), Inputs: []control.Field{}, Outputs: []control.Field{}}
			for _, f := range g.Inputs {
				item.Inputs = append(item.Inputs, field(f))
			}
			for _, f := range o.Outputs {
				if slices.Contains(g.Outputs, f.Key) {
					item.Outputs = append(item.Outputs, field(f))
				}
			}
			out.Operations = append(out.Operations, item)
		}
		return nil
	})
	if err != nil {
		return control.Catalog{}, err
	}
	return out, nil
}

func allowed(g api.ClientScope, op api.OperationRef) (api.ClientOperation, error) {
	if g.InstanceID == op.InstanceID {
		for _, o := range g.Operations {
			if o.Key == op.Key && o.Version == op.Version {
				return o, nil
			}
		}
	}
	return api.ClientOperation{}, access.ErrDenied
}

func (s *Service) Submit(ctx context.Context, bearer string, ref api.OperationRef, key string, body []byte) (control.Accepted, error) {
	var out control.Accepted
	err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		ctx = s.Scenes.AppPreflight(ctx, tx, ref)
		v, err := s.Access(ctx, tx, bearer)
		if err != nil {
			return err
		}
		o, err := allowed(v.Scope, ref)
		if err != nil {
			return err
		}
		if len(body) > 16384 || !fields.Values(o.Inputs, body) {
			return access.ErrInvalid
		}
		// Values has already rejected duplicates, nested values, invalid numbers
		// and integers outside the exact JSON range. Normalize scalar spellings
		// before hashing so 2 and 2.0 for a number or equivalent string escapes
		// identify the same request. Preserve missing optional fields.
		var scalars map[string]any
		if err := json.Unmarshal(body, &scalars); err != nil {
			return access.ErrInvalid
		}
		for k, x := range scalars {
			if n, ok := x.(float64); ok && n == 0 {
				scalars[k] = 0
			}
		}
		normalized, err := json.Marshal(scalars)
		if err != nil {
			return err
		}
		in := api.SceneInvoke{Operation: ref, BindingRevision: v.Scope.BindingRevision, InputsJSON: string(normalized), Key: key}
		r, _, err := s.Scenes.InvokeApp(verified(ctx, tx, v), tx, v.Client, in)
		if err != nil {
			return exposed(err)
		}
		out = control.Accepted{ID: r.ID, StatusURL: "/open/v1/invocations/" + r.ID, AcceptedAt: r.AcceptedAt}
		return nil
	})
	if err != nil {
		return control.Accepted{}, err
	}
	return out, nil
}

func publicReason(s string) string {
	switch s {
	case "", "offline", "revoked", "timeout", "output", "target", "unsent", "transport", "branch", "parent", "route", "changed", "invalid", "denied", "blocked":
		return s
	}
	return "unavailable"
}

// Report only the root's declared outputs and role ordinals. Omit device and
// command identities, graph details, downstream calls and reconciliation notes.
func project(r api.SceneInvocation, g api.ClientOperation) (control.Invocation, error) {
	c := r.Calls[0]
	out := control.Invocation{ID: r.ID, InstanceID: c.Operation.InstanceID, Key: g.Key, Version: g.Version, State: r.State, Reason: publicReason(r.Reason), AcceptedAt: r.AcceptedAt, Deadline: c.Deadline, FinishedAt: r.FinishedAt, Outputs: map[string]json.RawMessage{}, Targets: []control.Target{}}
	for _, t := range c.Targets {
		out.Targets = append(out.Targets, control.Target{Role: t.Role, Index: t.Ordinal, State: t.State, Reason: publicReason(t.Reason), SentAt: t.SentAt, ReceivedAt: t.ReceivedAt, FinishedAt: t.FinishedAt, Confirmation: t.Confirmation, ConfirmedAt: t.ConfirmedAt, LateOutcome: t.LateOutcome})
	}
	if c.OutputsJSON != "" && len(g.Outputs) > 0 {
		var values map[string]json.RawMessage
		if err := json.Unmarshal([]byte(c.OutputsJSON), &values); err != nil {
			return control.Invocation{}, err
		}
		for _, k := range g.Outputs {
			if x, ok := values[k]; ok {
				out.Outputs[k] = x
			}
		}
	}
	return out, nil
}

func (s *Service) Result(ctx context.Context, bearer, id string) (control.Invocation, error) {
	var out control.Invocation
	// Refreshing committed device receipts may finalize a run. It never admits
	// a request, wakes a graph or resubmits a device command.
	err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		v, err := s.Access(ctx, tx, bearer)
		if err != nil {
			return err
		}
		r, err := s.Scenes.AppResult(verified(ctx, tx, v), tx, v.Client, id)
		if err != nil {
			return exposed(err)
		}
		g, err := allowed(v.Scope, r.Calls[0].Operation)
		if err != nil {
			return err
		}
		out, err = project(r, g)
		return err
	})
	if err != nil {
		return control.Invocation{}, err
	}
	return out, nil
}
