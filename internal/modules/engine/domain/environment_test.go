package domain

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestEnvironmentSourcesOnlyPausedOrManualStart(t *testing.T) {
	n := api.GraphNode{Type: "engine.start", Environment: []api.GraphEnvironmentSource{{Kind: "file"}}}
	for _, scope := range [][]string{{}, {"MANUAL"}} {
		n.Sources = scope
		if !ValidEnvironmentSources(n) {
			t.Fatal("rejected start", scope)
		}
	}
	for _, scope := range [][]string{nil, {"API"}, {"GIT_PUSH"}, {"MANUAL", "UPSTREAM"}, {"SCHEDULE", "MANUAL"}, {"MANUAL", "MANUAL"}} {
		n.Sources = scope
		if ValidEnvironmentSources(n) {
			t.Fatal("accepted automatic or unknown scope", scope)
		}
	}
	n.Sources = []string{"MANUAL"}
	n.Type = "delivery.shell"
	if ValidEnvironmentSources(n) {
		t.Fatal("accepted source on a provider step")
	}
	n.Type = "engine.start"
	n.Environment = make([]api.GraphEnvironmentSource, 41)
	if ValidEnvironmentSources(n) {
		t.Fatal("accepted oversized layer list")
	}
}
