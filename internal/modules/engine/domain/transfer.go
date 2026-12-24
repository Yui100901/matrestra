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

// A placeholder is used only for structural checks and never persisted.
// Both the default source policy and duplicate detection still apply.
func TrialInputs(v api.RuleSpec) []api.GraphValue {
	if v.Artifact == nil {
		return v.Inputs
	}
	return append(slices.Clone(v.Inputs), api.GraphValue{Name: v.Artifact.Parameter, Value: "AAAAAAAAAAAAAAAAAAAAAAAAAA"})
}
