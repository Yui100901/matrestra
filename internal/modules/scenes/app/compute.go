package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"

	"github.com/Yui100901/matrestra/api"
	engine "github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/scenes/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/fields"
)

func graphInputs(inputs string, specs []api.FieldSpec) ([]api.GraphValue, error) {
	var data map[string]json.RawMessage
	if json.Unmarshal([]byte(inputs), &data) != nil {
		return nil, access.ErrInvalid
	}
	var out []api.GraphValue
	for _, f := range specs {
		raw, ok := data[f.Key]
		if !ok {
			continue
		}
		value := string(raw)
		if f.Type == "string" && json.Unmarshal(raw, &value) != nil {
			return nil, access.ErrInvalid
		}
		out = append(out, api.GraphValue{Name: f.Key, Value: value})
	}
	return out, nil
}

// Only named outputs of successful end nodes leave the pinned graph.
// Reject ambiguous assignments, including conflicting parallel branches.
func graphOutputs(ends []engine.End, specs []api.FieldSpec) (string, []string, error) {
	out := map[string]json.RawMessage{}
	var selected []string
	for _, end := range ends {
		selected = append(selected, end.Node)
		for _, entry := range end.Values {
			f, ok := domain.Field(specs, entry.Name)
			if !ok {
				continue
			}
			if _, dup := out[f.Key]; dup {
				return "", nil, access.ErrConflict
			}
			raw := []byte(entry.Value)
			if f.Type == "string" {
				raw, _ = json.Marshal(entry.Value)
			}
			out[f.Key] = raw
		}
	}
	data, err := json.Marshal(out)
	if err != nil || len(selected) == 0 || !fields.Values(specs, data) {
		return "", nil, access.ErrInvalid
	}
	return string(data), selected, nil
}

func (r *invocation) activate(i int, live []bound, now int64) error {
	c, st := &r.View.Calls[i], &r.Steps[i]
	if i > 0 {
		parent := r.View.Calls[st.Parent]
		edge := live[st.Parent].Op.View.Children[st.Edge]
		if parent.State == "skipped" || parent.State == "ready" && !slices.Contains(r.Steps[st.Parent].Selected, edge.End) {
			c.State, c.Reason = "skipped", "branch"
			for j := range c.Targets {
				c.Targets[j].State, c.Targets[j].Reason = "skipped", "branch"
			}
			return nil
		}
		if parent.State != "ready" {
			return nil
		}
		var source map[string]json.RawMessage
		if err := json.Unmarshal([]byte(parent.OutputsJSON), &source); err != nil {
			return err
		}
		var ok bool
		st.Inputs, ok = domain.Map(edge.Inputs, source, live[i].Op.View.Inputs)
		if !ok {
			return access.ErrInvalid
		}
		c.Deadline = min(parent.Deadline, now+live[i].Op.View.TimeoutSeconds*1000)
	}
	if c.Deadline <= now {
		return access.ErrConflict
	}
	c.State = "ready"
	if c.Kind == "flow" {
		c.State = "computing"
	}
	return nil
}

func (s *Service) compute(ctx context.Context, tx *sql.Tx, r *invocation, i int, o api.SceneOperation) error {
	c, st := &r.View.Calls[i], &r.Steps[i]
	p := r.pinned(i, o)
	if c.RunID == "" {
		values, err := graphInputs(st.Inputs, o.Inputs)
		if err != nil {
			return err
		}
		if err := save(ctx, tx, r, s.Bus.Now().UnixMilli()+1000); err != nil {
			return err
		}
		run, err := s.Graphs.StartPinned(ctx, tx, st.Actor, p, values)
		if err != nil {
			return err
		}
		c.RunID = run.ID
		if err := s.Bus.Audit(ctx, tx, r.trace(run.ID), "scenes.graph", "ok"); err != nil {
			return err
		}
	}
	status, err := s.Graphs.PinnedStatus(ctx, tx, st.Actor, p, c.RunID)
	if err != nil {
		return err
	}
	if status.Run.Status == "running" {
		return nil
	}
	if status.Run.Status != "success" {
		return access.ErrConflict
	}
	c.OutputsJSON, st.Selected, err = graphOutputs(status.Ends, o.Outputs)
	if err != nil {
		return err
	}
	c.State = "ready"
	return nil
}

// A pending graph can only unblock the tree in the coordinator, never in
// a history read. No device operation is queued until every selected flow
// (including descendants) has completed its local calculations.
func (s *Service) advance(ctx context.Context, tx *sql.Tx, r *invocation, live []bound) error {
	waiting := false
	for i := range r.Steps {
		c := &r.View.Calls[i]
		if c.State == "pending" {
			if err := r.activate(i, live, s.Bus.Now().UnixMilli()); err != nil {
				return err
			}
		}
		if c.State == "computing" {
			if err := s.compute(ctx, tx, r, i, live[i].Op.View); err != nil {
				return err
			}
		}
		if c.State == "pending" || c.State == "computing" {
			waiting = true
		}
	}
	if waiting {
		return save(ctx, tx, r, s.Bus.Now().UnixMilli()+1000)
	}
	return s.release(ctx, tx, r, live)
}
