package domain

import (
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestTypedEntryValues(t *testing.T) {
	fallback := "fallback"
	ports := []api.GraphPort{
		{Name: "missing", Kind: "text"},
		{Name: "message", Kind: "text", Default: &fallback},
		{Name: "copies", Kind: "integer", Overrides: []string{"MANUAL"}},
		{Name: "publish", Kind: "boolean"},
		{Name: "systems", Kind: "multi", Options: []string{"linux", "win", "osx"}, Limit: 2},
	}
	if !validPorts(ports) {
		t.Fatal("valid ports rejected")
	}
	givens := []api.GraphValue{{Name: "message", Value: ""}, {Name: "copies", Value: "0"}, {Name: "publish", Value: "false"}, {Name: "systems", Value: `["linux","win"]`}}
	if out, err := values(ports, givens, "MANUAL"); err != nil || !slices.Equal(givens, out) {
		t.Fatal(out, err)
	}
	if out, err := values(ports, nil, "WEBHOOK"); err != nil || len(out) != 1 || out[0].Value != fallback {
		t.Fatal(out, err)
	}
	if _, err := values(ports, givens, "WEBHOOK"); err == nil {
		t.Fatal("disallowed override")
	}
	for _, v := range []string{`["linux","linux"]`, `["linux","win","osx"]`, `["Linux"]`, `null`, `[null]`, "", `1`} {
		if ValidValue(ports[4], v) {
			t.Fatal(v)
		}
	}
	if !ValidValue(ports[4], "[]") {
		t.Fatal("empty optional list")
	}
	ports[4].Required = true
	if ValidValue(ports[4], "[]") {
		t.Fatal("empty required list")
	}
	ports[4].Limit = 4
	if validPorts(ports) {
		t.Fatal("oversized limit")
	}
	for _, v := range []string{"1.0", "1e5", "01", "-0", "+1", "9223372036854775808", "-9223372036854775809"} {
		if ValidValue(ports[2], v) {
			t.Fatal(v)
		}
	}
	if !ValidValue(ports[2], "-9223372036854775808") {
		t.Fatal("min int")
	}
	for _, kind := range []string{"repository", "artifact"} {
		p := api.GraphPort{Kind: kind}
		if ValidValue(p, "../release") || ValidValue(p, "https://example.org") || !ValidValue(p, "AAAAAAAAAAAAAAAAAAAAAAAAAA") {
			t.Fatal(p)
		}
	}
	for _, name := range []string{"MATRESTRA_RUN_ID", "matrestra_param_x", "password", "cloud_token", "credential", "API_KEY"} {
		if validPorts([]api.GraphPort{{Kind: "text", Name: name}}) {
			t.Fatal(name)
		}
	}
	if !validPorts([]api.GraphPort{{Kind: "credential", Name: "cloud_token"}}) {
		t.Fatal("credential reference")
	}
}
