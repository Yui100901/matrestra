package host

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/notes"
	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
)

func TestModuleChecksAreReadOnlyAndAuthorized(t *testing.T) {
	h := newLab(t, notes.Bundle)
	r := router(func() bool { return true })
	calls := 0
	checks := moduleChecks{
		"notes":  func() []api.ModuleCheck { calls++; return []api.ModuleCheck{{Code: "local_only", Ready: true}} },
		"absent": func() []api.ModuleCheck { t.Fatal("checked uninstalled module"); return nil },
	}
	mountModules(r, h.Manager, checks)
	read := func(status int) []api.ModuleStatus {
		t.Helper()
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/modules", nil))
		if rec.Code != status {
			t.Fatalf("got %d, want %d", rec.Code, status)
		}
		var list []api.ModuleStatus
		if status == 200 {
			if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
				t.Fatal(err)
			}
		}
		return list
	}
	plan, err := h.Preview(t.Context(), "notes", true)
	if err != nil || plan.Token == "" || len(plan.Checks) > 0 {
		t.Fatal(plan, err)
	}
	for range 2 {
		list := read(200)
		if len(list) != 3 || list[2].ID != "notes" || list[2].State != "disabled" || list[2].Revision != plan.Revision || len(list[2].Checks) != 1 || !list[2].Checks[0].Ready {
			t.Fatal(list)
		}
	}
	if state, err := h.Apply(t.Context(), plan.Token); err != nil || state != "enabled" {
		t.Fatal("reading changed the impact", err)
	}
	h.actor = lifecycle.Identity{}
	read(403)
	if calls != 2 {
		t.Fatal("checks ran without permission", calls)
	}
}

func TestModuleDeviceReadinessTracksConfiguredTransports(t *testing.T) {
	for _, tls := range []bool{false, true} {
		for _, broker := range []bool{false, true} {
			checks := moduleChecks{}
			checks.devices(tls, broker)
			for _, id := range []string{"https", "wss", "mqtt"} {
				want := tls
				if id == "mqtt" {
					want = broker
				}
				if flags := checks[id](); len(flags) != 1 || flags[0].Ready != want {
					t.Fatal(id, flags)
				}
			}
		}
	}
}
