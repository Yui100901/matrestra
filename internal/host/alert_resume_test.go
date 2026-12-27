//go:build iot || rooms || sensors || complete

package host

import (
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/events"
	iam "github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
)

func TestHTTPSAlertPlanIsolation(t *testing.T) {
	h := sensorFixture(t, events.Bundle)
	s := eventService(h.runtime())
	_, editor, _ := h.operator(t, "windows", "telemetry.read", "events.read", "events.manage", "events.subscribe")
	id := h.node.ID
	window, err := s.Configure(editor, api.Window{NodeID: id, NodeRevision: h.node.Revision, Key: "brightness", Enabled: true, Above: 90, Below: 70, Seconds: 60})
	if err != nil {
		t.Fatal(err)
	}
	follow, err := s.Follow(editor, api.Follow{NodeID: id, NodeRevision: h.node.Revision, Field: "property.brightness", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	unchanged := func() {
		t.Helper()
		board, err := s.Board(editor, api.NodeRef{ID: id})
		if err != nil || len(board.Windows) != 1 || board.Windows[0].Policy != window.Policy ||
			len(board.Follows) != 1 || board.Follows[0] != follow {
			t.Fatal("preview or rejected stop changed monitoring", board, err)
		}
	}
	plan, err := h.Preview(h.admin, "events", false)
	if err != nil || plan.Token == "" || plan.Outstanding != 0 || plan.Waiting != 0 {
		t.Fatal("expected preview without pending work", err)
	}
	unchanged()
	if _, err := h.Apply(editor, plan.Token); !errors.Is(err, lifecycle.ErrDenied) {
		t.Fatal("window permission allowed module stop", err)
	}
	h.advance(time.Minute)
	if _, err := h.Apply(h.admin, plan.Token); !errors.Is(err, lifecycle.ErrConflict) {
		t.Fatal("expired preview", err)
	}
	unchanged()
	other, err := h.s.CreateSpace(h.admin, api.CreateSpace{Slug: "west", Name: "西区"})
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := h.Preview(h.admin, "events", false)
	if err != nil || fresh.Token == "" {
		t.Fatal("new preview", err)
	}
	token, err := h.s.Switch(h.admin, api.SwitchSpace{ID: other.ID})
	if err != nil {
		t.Fatal(err)
	}
	west := iam.WithSession(t.Context(), token)
	if _, err := h.Apply(west, fresh.Token); !errors.Is(err, lifecycle.ErrDenied) {
		t.Fatal("cross-space preview", err)
	}
	if board, err := s.Board(west, api.NodeRef{ID: id}); !errors.Is(err, access.ErrDenied) || len(board.Windows)+len(board.Follows) > 0 {
		t.Fatal("cross-space monitoring", err)
	}
	unchanged()
}

func TestAlertPreviewWithoutEvents(t *testing.T) {
	h := featureFixture(t)
	if plan, err := h.Preview(h.admin, "events", false); !errors.Is(err, lifecycle.ErrNotInstalled) || plan.Token != "" {
		t.Fatal("uninstalled module returned a usable preview", err)
	}
}
