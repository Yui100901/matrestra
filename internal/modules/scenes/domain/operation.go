package domain

import (
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/fields"
)

type OperationIssue int

const (
	ValidOperation OperationIssue = iota
	InvalidOperation
	InvalidInputs
	InvalidOutputs
	MissingFlowTarget
)

func CheckOperation(t api.SceneTemplate, i api.SceneInstance, o api.SceneOperation) OperationIssue {
	if o.Ref.InstanceID != i.ID || o.Ref.Version < 1 || !public(o.Ref.Key) || !fields.Name(o.Name) || o.BindingRevision != i.Revision ||
		o.Disabled || o.TimeoutSeconds < 1 || o.TimeoutSeconds > 3600 || o.Concurrency < 1 || o.Concurrency > 64 || o.MaxExpanded < 1 || o.MaxExpanded > 128 ||
		len(o.Children) > 16 || len(o.Effects) > 32 {
		return InvalidOperation
	}
	if !Subset(t.Inputs, o.Inputs) {
		return InvalidInputs
	}
	if !Subset(t.Outputs, o.Outputs) {
		return InvalidOutputs
	}
	if o.Kind == "flow" && (o.GraphID == "" || o.GraphVersion < 1 || o.Entry == "") {
		return MissingFlowTarget
	}
	if !validEndpoints(t, o) {
		return InvalidOperation
	}
	return ValidOperation
}

// A single action has exactly one real endpoint. Fan-out is explicit in a
// bound flow, including the particular end node that must have succeeded.
func validEndpoints(t api.SceneTemplate, o api.SceneOperation) bool {
	if (o.Source == "FLOW_CALL") != (o.CallerProject != "") || (o.Source == "RESOURCE_EVENT") != (o.Trigger != nil) {
		return false
	}
	switch o.Source {
	case "API", "APP", "FLOW_CALL":
	case "RESOURCE_EVENT":
		tr := o.Trigger
		r, ok := Role(t, tr.Role)
		if !ok || r.Count != 1 || len(o.Inputs) > 0 || !slices.Contains(r.Fields, tr.Field) {
			return false
		}
		if tr.Kind == "event" {
			if !strings.HasPrefix(tr.Field, "event.") {
				return false
			}
		} else if !slices.Contains([]string{"sustained", "recovery"}, tr.Kind) || !strings.HasPrefix(tr.Field, "property.") {
			return false
		}
	default:
		return false
	}
	if o.Kind == "action" {
		if o.GraphID != "" || o.GraphVersion != 0 || len(o.Effects) != 1 || len(o.Children) > 0 || o.Entry != o.Effects[0].Action || o.Effects[0].End != "" {
			return false
		}
	} else if o.Kind != "flow" {
		return false
	}
	used := map[string]bool{}
	for _, e := range o.Effects {
		r, ok := Role(t, e.Role)
		if !ok || !slices.Contains(r.Fields, "action."+e.Action) || used[e.Role] || o.Kind == "action" && r.Count != 1 || o.Kind == "flow" && e.End == "" {
			return false
		}
		used[e.Role] = true
	}
	for _, c := range o.Children {
		if c.End == "" || c.Operation.InstanceID == "" || c.Operation.Version < 1 || !public(c.Operation.Key) {
			return false
		}
	}
	return true
}

func compatible(port api.GraphPort, f api.FieldSpec) bool {
	if port.Name != f.Key {
		return false
	}
	if port.Kind == "text" {
		return f.Type == "string"
	}
	if port.Kind == "select" {
		if f.Type != "string" || len(f.Choices) == 0 {
			return false
		}
		for _, c := range f.Choices {
			if !slices.Contains(port.Options, c) {
				return false
			}
		}
		return true
	}
	return port.Kind == f.Type
}

func Graph(o api.SceneOperation, plan api.GraphPlan) bool {
	valid := false
	for _, n := range plan.Draft.Nodes {
		if n.ID != o.Entry || n.Type != "engine.start" || !slices.Contains(n.Sources, o.Source) {
			continue
		}
		valid = true
		for _, p := range n.Parameters {
			f, ok := Field(o.Inputs, p.Name)
			if p.Required && p.Default == nil && p.Setting == nil && (!ok || !f.Required) {
				return false
			}
		}
		for _, f := range o.Inputs {
			if !slices.ContainsFunc(n.Parameters, func(p api.GraphPort) bool {
				return p.Setting == nil && compatible(p, f) && (len(p.Overrides) == 0 || slices.Contains(p.Overrides, o.Source))
			}) {
				return false
			}
		}
	}
	if !valid {
		return false
	}
	for _, out := range o.Outputs {
		found := false
		for _, n := range plan.Draft.Nodes {
			if n.Type == "engine.end" && slices.ContainsFunc(n.Outputs, func(p api.GraphPort) bool { return compatible(p, out) }) {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// EndFields deliberately exposes only the operation's public projection.
func EndFields(o api.SceneOperation, plan api.GraphPlan, id string) ([]api.FieldSpec, bool) {
	for _, n := range plan.Draft.Nodes {
		if n.Type != "engine.end" || n.ID != id {
			continue
		}
		var out []api.FieldSpec
		for _, p := range n.Outputs {
			if f, ok := Field(o.Outputs, p.Name); ok && compatible(p, f) {
				f.Required = f.Required && p.Required
				out = append(out, f)
			}
		}
		return out, true
	}
	return nil, false
}
