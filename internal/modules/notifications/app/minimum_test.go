package app

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestEmailMinimum(t *testing.T) {
	for _, c := range []struct {
		level string
		want  int
	}{
		{deviceLevel("event"), 0},
		{deviceLevel("sustained"), 2},
		{deviceLevel("recovery"), 1},
		{serviceLevel(api.ServiceEvent{Kind: "pending"}), 0},
		{serviceLevel(api.ServiceEvent{Kind: "muted"}), 0},
		{serviceLevel(api.ServiceEvent{Kind: "recovered"}), 1},
		{serviceLevel(api.ServiceEvent{Kind: "retired"}), 1},
		{serviceLevel(api.ServiceEvent{Kind: "open", Cause: "latency"}), 2},
		{serviceLevel(api.ServiceEvent{Kind: "open", Cause: "certificate_expiring"}), 2},
		{serviceLevel(api.ServiceEvent{Kind: "open", Cause: "certificate_expired"}), 3},
		{serviceLevel(api.ServiceEvent{Kind: "open", Cause: "status"}), 3},
	} {
		for threshold, name := range []string{"invalid", "normal", "warning", "failure"} {
			p := profile{Minimum: name}
			if p.accepts(c.level) != (threshold > 0 && threshold <= c.want) {
				t.Fatalf("minimum %q level %q", name, c.level)
			}
		}
	}
}
