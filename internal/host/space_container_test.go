package host

import (
	"context"
	"database/sql"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func TestSpaceLifecycleContainerStopAndReceipt(t *testing.T) {
	h := newContainerLab(t, "test")
	pause := func() {
		t.Helper()
		if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
			now := h.bus.Now().UnixMilli()
			v, err := containers.Bundle.Space.Inspect(ctx, tx, h.space, now)
			if err != nil || v.Running != 1 {
				t.Fatalf("expected one in progress %+v %v", v, err)
			}
			if err := containers.Bundle.Space.Pause(ctx, tx, h.space, now); err != nil {
				return err
			}
			return h.bus.SetSpaceState(ctx, tx, h.space, work.SpaceDraining)
		}); err != nil {
			t.Fatal(err)
		}
	}
	resume := func() {
		t.Helper()
		if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
			return h.bus.SetSpaceState(ctx, tx, h.space, work.SpaceActive)
		}); err != nil {
			t.Fatal(err)
		}
	}
	preview := h.capture(t)
	queued := h.apply(t, h.capture(t), h.actor, "execute")
	pause()
	h.worker.Cycle(t.Context())
	if x := h.get(t, queued.ID); x.State != "failed" || x.Outcome != "space_paused" || h.runtime.captures != 0 {
		t.Fatal(x.State, x.Outcome, h.runtime.captures)
	}
	resume()
	if _, err := h.service.PreviewDecision(h.actor, api.ContainerDecision{ContainerRef: preview.ContainerRef, Action: "execute"}); err == nil {
		t.Fatal("preview survived pause")
	}
	capture := h.apply(t, h.capture(t), h.actor, "execute")
	h.worker.Cycle(t.Context())
	if x := h.get(t, capture.ID); x.State != "success" || h.runtime.captures != 1 {
		t.Fatal(x.State, x.Outcome, h.runtime.captures)
	}
	h.runtime.afterRestore = pause
	restore := h.apply(t, h.restore(t, capture.ID), h.actor, "execute")
	h.worker.Cycle(t.Context())
	if x := h.get(t, restore.ID); x.State != "success" || h.runtime.restores != 1 {
		t.Fatal(x.State, x.Outcome, h.runtime.restores)
	}
	resume()
	h.runtime.unhealthy = true
	uncertain := h.apply(t, h.restore(t, capture.ID), h.actor, "execute")
	h.worker.Cycle(t.Context())
	if x := h.get(t, uncertain.ID); x.State != "review" || h.runtime.restores != 2 {
		t.Fatal(x.State, x.Outcome, h.runtime.restores)
	}
	resume()
	h.worker.Cycle(t.Context())
	if h.runtime.restores != 2 || h.runtime.inspections != 0 {
		t.Fatal("unknown result replayed")
	}
	other := h.restore(t, capture.ID)
	if _, err := h.service.PreviewDecision(h.actor, api.ContainerDecision{ContainerRef: other.ContainerRef, Action: "execute"}); err == nil {
		t.Fatal("released ambiguous operation")
	}
	h.apply(t, h.get(t, uncertain.ID), h.actor, "abandon")
	if _, err := h.service.PreviewDecision(h.actor, api.ContainerDecision{ContainerRef: other.ContainerRef, Action: "execute"}); err != nil {
		t.Fatal("retained reconciled operation", err)
	}
}
