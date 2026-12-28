package app

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
)

func TestProjectVerifiedRollback(t *testing.T) {
	o := operation{ContainerOperation: api.ContainerOperation{Kind: "compose", State: "failed", Outcome: "restored_original"}}
	if restoredCompose(o) {
		t.Fatal("restoration without instances")
	}
	o.ComposeInstances = []engine.ComposeInstance{{ID: "previous"}}
	if !restoredCompose(o) {
		t.Fatal("verified restoration missing")
	}
	o.Kind = "deploy"
	if restoredCompose(o) {
		t.Fatal("ordinary deployment reported rollback")
	}
	o.Kind, o.State = "compose", "review"
	if restoredCompose(o) {
		t.Fatal("unknown outcome reported rollback")
	}
	o.State, o.Outcome = "failed", "compose_refused"
	if restoredCompose(o) {
		t.Fatal("refusal reported rollback")
	}
}
