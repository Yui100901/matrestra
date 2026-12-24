package domain

import (
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestBoundEntryRejectsFallbackAndSpoofing(t *testing.T) {
	pin := api.SettingRef{ID: "ABCDEFGHIJKLMNOPQRSTUVWXYZ", Version: 1}
	p := api.GraphPort{Name: "flag", Kind: "boolean", Setting: &pin, Required: true}
	if validPorts([]api.GraphPort{p}) || !checkPorts([]api.GraphPort{p}, true) {
		t.Fatal("pin only valid on start")
	}
	for _, kind := range []string{"integer", "credential", "artifact", "multi", "select"} {
		invalid := p
		invalid.Kind = kind
		if ValidSetting(invalid) {
			t.Fatal(kind)
		}
	}
	fallback := "false"
	if ValidSetting(api.GraphPort{Name: "flag", Kind: "boolean", Setting: &pin, Default: &fallback}) || ValidSetting(api.GraphPort{Name: "flag", Kind: "boolean", Setting: &pin, Overrides: []string{"API"}}) {
		t.Fatal("ambiguous")
	}
	plan := api.GraphPlan{Draft: api.GraphDraft{Nodes: []api.GraphNode{{ID: "start", Type: "engine.start", Parameters: []api.GraphPort{p}, Sources: []string{"CRON"}}}}}
	if _, err := Entry(plan, "start", "CRON", nil); err == nil {
		t.Fatal("no resolver")
	}
	fixed := map[api.SettingRef]string{pin: "false"}
	values, err := BoundEntry(plan, "start", "CRON", nil, fixed)
	if err != nil || !slices.Equal(values, []api.GraphValue{{Name: "flag", Value: "false"}}) || plan.Draft.Nodes[0].Parameters[0].Default != nil {
		t.Fatal("wrong value or mutated plan", values, err)
	}
	if _, err := BoundEntry(plan, "start", "CRON", values, fixed); err == nil {
		t.Fatal("explicit override")
	}
	r := api.RuleSpec{Entry: "start", Source: "CRON"}
	if err := ValidateBinding(plan, r); err != nil {
		t.Fatal(err)
	}
	r.Inputs = values
	if err := ValidateBinding(plan, r); err == nil {
		t.Fatal("static override")
	}
}
