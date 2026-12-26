package host

import (
	"context"
	"database/sql"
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

func TestReconciliationSummaryIsScoped(t *testing.T) {
	h := newLab(t, notes.Bundle)
	ctx := t.Context()
	h.change(t, "notes", true)
	id, err := h.Start(ctx, "notes")
	if err != nil {
		t.Fatal(err)
	}
	if state := h.change(t, "notes", false); state != lifecycle.Draining {
		t.Fatal(state)
	}
	err = h.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		for _, space := range []string{"east", "west"} {
			for _, state := range []string{"verify", "review", "queued", "done"} {
				if space == "west" && state == "verify" {
					continue
				}
				_, err := tx.ExecContext(ctx, `INSERT INTO jobs(id,module,kind,space_id,actor,subject,target,cause,priority,recovery,state,created_at,due_at)
 VALUES(?,'platform','tick',?,'actor','subject','private-object','secret-cause',1,'manual',?,1,1)`, space+state, space, state)
				if err != nil {
					return err
				}
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO outbox(id,consumer,module,space_id,topic,target,cause,created_at,available_at,state)
 VALUES('private-id','subscriber','platform','east','topic','private-object','secret-cause',1,1,'review')`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	verify := func(space string, expected ...int) {
		t.Helper()
		h.actor.Space = space
		items, err := h.List(ctx)
		if err != nil || len(items[0].Checks) != len(expected) {
			t.Fatal("unexpected summary", items, err)
		}
		for i, check := range items[0].Checks {
			if check.Count == nil || *check.Count != expected[i] || check.Ready != (expected[i] == 0) {
				t.Fatalf("%s %s unexpected count", space, check.Code)
			}
		}
	}
	verify("east", 2, 1, 1)
	verify("west", 1, 0, 0)
	verify("east", 2, 1, 1)
	if err = h.Receipt(ctx, "notes", id); err != nil {
		t.Fatal(err)
	}
	verify("east", 2, 1, 0)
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
