package host

import (
	"errors"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	inventory "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func markOpsServer(t *testing.T, h *opsGroup, id string, tags ...string) {
	t.Helper()
	servers, err := h.inventory.Servers(h.actor)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range servers {
		if v.ID != id {
			continue
		}
		v.Profile.Tags = tags
		_, err = h.inventory.SaveServer(h.actor, api.SaveServer{
			SaveNode: api.SaveNode{Change: api.NodeChange{Action: "profile", ID: id, Revision: v.Revision}},
			Profile:  v.Profile,
		})
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Fatal("missing server")
}

func comparisonRule(t *testing.T, h *opsGroup) api.OpsSavedTarget {
	t.Helper()
	h.svc.Servers = inventory.ServersInTx
	markOpsServer(t, h, h.servers[0], "east", "web")
	rule, err := h.svc.SaveTarget(h.actor, api.OpsSavedTarget{
		Name: "动态运维目标", Tags: []string{"east", "web"},
		Confirmed: []string{"forged"}, ConfirmedAt: 1,
	})
	if err != nil || len(rule.Confirmed) > 0 || rule.ConfirmedAt > 0 {
		t.Fatal("trusted caller supplied baseline", rule, err)
	}
	return rule
}

func TestOpsSavedTargetConfirmation(t *testing.T) {
	h := groupedOps(t, 4)
	rule := comparisonRule(t, h)
	d := api.OpsDefinition{Name: "校验清单", Kind: "command", Command: "uptime", Nodes: h.servers[:1], Batches: []int{1}, Threshold: 1}
	input := api.OpsChange{Action: "run", Definition: d, SavedTarget: &rule.OpsRef}
	cancelled := h.preview(t, input)
	p := h.preview(t, input)
	accepted := h.impact(t, p)
	check := func(want []string) {
		t.Helper()
		page, err := h.svc.List(h.actor)
		if err != nil || len(page.SavedTargets) != 1 || !slices.Equal(page.SavedTargets[0].Confirmed, want) || (page.SavedTargets[0].ConfirmedAt == 0) != (len(want) == 0) {
			t.Fatal("wrong confirmation", page.SavedTargets, err)
		}
	}
	check(nil)
	markOpsServer(t, h, h.servers[1], "east", "web")
	if _, err := h.svc.Review(h.actor, api.OpsReview{ID: cancelled.ID}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("membership changed before review", err)
	}
	if _, err := h.svc.Apply(h.actor, accepted); !errors.Is(err, access.ErrConflict) {
		t.Fatal("membership changed before apply", err)
	}
	if _, err := h.svc.Preview(h.actor, input); !errors.Is(err, access.ErrConflict) {
		t.Fatal("subset accepted as full match", err)
	}
	check(nil)
	input.Definition.Nodes = []string{h.servers[1], h.servers[0]}
	input.Definition.Batches = []int{1, 1}
	id := applyOps(t, h.svc, h.actor, input).RunID
	check(input.Definition.Nodes)
	// A later rule change must not broaden or disable already confirmed work.
	markOpsServer(t, h, h.servers[2], "east", "web")
	h.cycle(t, id)
	if after := h.cycle(t, id); after.Summary.Status != "success" || !slices.Equal(h.calls, input.Definition.Nodes) {
		t.Fatal("confirmed batch moved", after.Summary, h.calls)
	}
	rule.Name = "新名称"
	changed, err := h.svc.SaveTarget(h.actor, rule)
	if err != nil {
		t.Fatal(err)
	}
	check(input.Definition.Nodes)
	input.Definition.Nodes, input.Definition.Batches = h.servers[:3], []int{1, 2}
	if _, err := h.svc.Preview(h.actor, input); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale rule", err)
	}
	input.SavedTarget, input.Action = &changed.OpsRef, "save"
	if _, err := h.svc.Preview(h.actor, input); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("unconfirmed manual save", err)
	}
	input.Definition.Cron, input.Definition.Zone, input.Definition.Missed = "0 9 * * *", "UTC", "skip"
	applyOps(t, h.svc, h.actor, input)
	check(input.Definition.Nodes)
}
