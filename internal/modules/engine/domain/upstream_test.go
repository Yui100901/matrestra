package domain

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestUpstreamStatusMatrix(t *testing.T) {
	for _, test := range []struct {
		status                    string
		success, failed, finished bool
	}{
		{"success", true, false, true},
		{"partial", false, true, true},
		{"failed", false, true, true},
		{"timeout", false, true, true},
		{"cancelled", false, false, true},
		{"running", false, false, false},
		{"review", false, false, false},
		{"", false, false, false},
	} {
		for event, want := range map[string]bool{"": test.success, "failed": test.failed, "finished": test.finished, "unknown": false} {
			if MatchesUpstream(event, test.status) != want {
				t.Fatalf("event %q on %q should match %v", event, test.status, want)
			}
		}
	}
}

func TestUpstreamFailureDoesNotConsumeArtifacts(t *testing.T) {
	source := api.GraphNode{ID: "entry", Type: "engine.start", Sources: []string{"UPSTREAM"}}
	run := func(spec api.RuleSpec) error {
		return ValidateBinding(api.GraphPlan{Draft: api.GraphDraft{Nodes: []api.GraphNode{source}}}, spec)
	}
	for _, event := range []string{"failed", "finished"} {
		v := api.RuleSpec{Source: "UPSTREAM", Entry: "entry", Event: event}
		source.Parameters = nil
		if err := run(v); err != nil {
			t.Fatal(err)
		}
		source.Parameters = []api.GraphPort{{Name: "package", Kind: "artifact"}}
		if run(v) == nil {
			t.Fatal("optional input", event)
		}
		v.Artifact = &api.ArtifactBinding{Parameter: "package", End: "end", Output: "package"}
		if run(v) == nil {
			t.Fatal("single mapping", event)
		}
		v.Artifacts = []api.ArtifactBinding{*v.Artifact}
		v.Artifact = nil
		if run(v) == nil {
			t.Fatal("multiple mappings", event)
		}
	}
}
