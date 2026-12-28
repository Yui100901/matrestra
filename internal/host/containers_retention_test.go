package host

import (
	"github.com/Yui100901/matrestra/api"
	"testing"
)

func TestContainerProtectionBoundToEngineAndRevision(t *testing.T) {
	h := newContainerLab(t, "test")
	req := api.ContainerPreview{Target: h.source, Kind: "protect_image", Image: fixtureImage().Pin("linux/amd64").ID, Reason: "keep for release"}
	plan := func() api.ContainerOperation {
		t.Helper()
		op, err := h.service.Preview(h.actor, req)
		if err != nil {
			t.Fatal(err)
		}
		return op
	}
	pair := []api.ContainerOperation{plan(), plan()}
	if done := h.apply(t, pair[0], h.actor, "execute"); done.State != "success" {
		t.Fatal(done.State)
	}
	stale := api.ContainerDecision{ContainerRef: pair[1].ContainerRef, Action: "execute"}
	if _, err := h.service.PreviewDecision(h.actor, stale); err == nil {
		t.Fatal("duplicate pin accepted")
	}
	for _, target := range []api.ContainerTarget{h.source, h.destination} {
		info, err := h.service.Inventory(h.actor, target)
		if err != nil || len(info.Images) != 1 || info.Images[0].Protected != (target == h.source) {
			t.Fatal("pin isolation", err)
		}
	}
	req.Kind = "unprotect_image"
	h.apply(t, plan(), h.actor, "execute")
	if _, err := h.service.PreviewDecision(h.actor, stale); err == nil {
		t.Fatal("previous revision reused")
	}
	req.Image, req.Name, req.Kind = "", "old", "protect_volume"
	h.apply(t, plan(), h.actor, "execute")
	info, err := h.service.Inventory(h.actor, h.source)
	if err != nil || !info.Volumes[0].Protected || info.Images[0].Protected {
		t.Fatal("volume retention", err)
	}
}
