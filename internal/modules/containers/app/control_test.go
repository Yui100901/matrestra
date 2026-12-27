package app

import (
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestControlImpact(t *testing.T) {
	var d transition
	d.Change.Action = "execute"
	for _, action := range []string{"start", "stop", "restart"} {
		d.Before.Kind = action
		in := api.ContainerPreview{Kind: action, ContainerID: strings.Repeat("c", 64), Reason: "maintenance"}
		if !validPreview(in) {
			t.Fatal(action)
		}
		in.PackageID = "unused"
		if validPreview(in) {
			t.Fatal("unexpected package")
		}
		d.Before.Host.Stage = "test"
		if d.direct() || d.requiresProof() {
			t.Fatal("test controls require one impact confirmation")
		}
		d.Before.Host.Stage = "production"
		if d.direct() || !d.requiresProof() {
			t.Fatal("production control bypassed proof")
		}
	}
}
