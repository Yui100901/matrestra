package domain

import (
	"slices"

	"github.com/Yui100901/matrestra/api"
)

// Validate only the explicitly named public end port. Intermediate outputs
// are never a data source for a downstream trigger.
func ArtifactPort(parent api.GraphPlan, b api.ArtifactBinding) bool {
	for _, n := range parent.Draft.Nodes {
		if n.ID == b.End && n.Type == "engine.end" {
			p, ok := port(n.Outputs, b.Output)
			return ok && p.Kind == "artifact"
		}
	}
	return false
}

// A named build port carries a definition even if the public end uses a
// different alias. Dynamic providers remain subject to actual receipt checks.
func CompatibleProducts(parent, child api.GraphPlan, rule api.RuleSpec) bool {
	nodes := make(map[string]api.GraphNode)
	for _, n := range parent.Draft.Nodes {
		nodes[n.ID] = n
	}
	for _, entry := range child.Draft.Nodes {
		if entry.ID != rule.Entry {
			continue
		}
		for _, binding := range ArtifactBindings(rule) {
			p, ok := port(entry.Parameters, binding.Parameter)
			if !ok {
				return false
			}
			if p.Product == nil {
				continue
			}
			for _, in := range nodes[binding.End].Inputs {
				if in.Name != binding.Output || nodes[in.From].Type != "delivery.shell" {
					continue
				}
				if product, named := api.PortProduct(in.Port); named && product != p.Product.Name {
					return false
				}
			}
		}
	}
	return true
}

func (x *Execution) Artifact(b api.ArtifactBinding) (api.GraphValue, bool) {
	if step := x.Step(b.End); step != nil && step.Status == "success" {
		for _, v := range step.Outputs {
			if v.Name == b.Output && opaqueID.MatchString(v.Value) {
				return api.GraphValue{Name: b.Parameter, Value: v.Value}, true
			}
		}
	}
	return api.GraphValue{}, false
}

// ArtifactBindings preserves old serialized rules. The two wire formats
// are mutually exclusive and may never override fixed rule inputs.
func ArtifactBindings(v api.RuleSpec) []api.ArtifactBinding {
	if v.Artifact != nil {
		return []api.ArtifactBinding{*v.Artifact}
	}
	return v.Artifacts
}

func (x *Execution) MappedArtifacts(v api.RuleSpec) ([]api.GraphValue, bool) {
	var out []api.GraphValue
	for _, b := range ArtifactBindings(v) {
		value, ok := x.Artifact(b)
		if !ok {
			return nil, false
		}
		out = append(out, value)
	}
	return out, true
}

// A placeholder is used only for structural checks and never persisted.
// Both the default source policy and duplicate detection still apply.
func TrialInputs(v api.RuleSpec) []api.GraphValue {
	out := slices.Clone(v.Inputs)
	for _, b := range ArtifactBindings(v) {
		out = append(out, api.GraphValue{Name: b.Parameter, Value: "AAAAAAAAAAAAAAAAAAAAAAAAAA"})
	}
	return out
}
