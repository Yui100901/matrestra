package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/iam"
	"github.com/Yui100901/matrestra/internal/modules/notes"
	"github.com/Yui100901/matrestra/internal/modules/reports"
	"github.com/Yui100901/matrestra/internal/platform"
	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/store"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type lab struct {
	key     []byte
	bundles []module.Bundle
	*lifecycle.Manager
	actor  lifecycle.Identity
	bus    *work.Bus
	now    time.Time
	db     *store.DB
	reopen func()
}

func newLab(t *testing.T, extras ...module.Bundle) *lab {
	t.Helper()
	ctx := t.Context()
	bundles := append([]module.Bundle{platform.Bundle, iam.Bundle}, extras...)
	root := t.TempDir()
	c := config.Config{Data: filepath.Join(root, "data"), KeyFile: filepath.Join(root, "key")}
	if err := config.Keygen(c.KeyFile); err != nil {
		t.Fatal(err)
	}
	key, err := c.Key()
	if err != nil {
		t.Fatal(err)
	}
	h := &lab{key: key, bundles: bundles, actor: lifecycle.Identity{Actor: "operator", Subject: "person", Space: "east", Revision: "1"}, now: time.Now()}
	h.reopen = func() {
		if h.db != nil {
			h.db.Close()
		}
		db, err := store.Open(ctx, c.Data, key)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		var schemas []store.Schema
		for _, b := range bundles {
			def, err := module.Parse(b.Manifest)
			if err != nil {
				t.Fatal(err)
			}
			schemas = append(schemas, store.Schema{Definition: def, Files: b.Migrations})
		}
		if err := db.Migrate(ctx, schemas); err != nil {
			t.Fatal(err)
		}
		h.db = db
		h.bus = work.New(db)
		h.bus.Now = func() time.Time { return h.now }
		h.Manager, err = lifecycle.New(ctx, h.bus, bundles, func(context.Context, *sql.Tx, string, string) (lifecycle.Identity, error) { return h.actor, nil })
		if err != nil {
			t.Fatal(err)
		}
		if err := h.Recover(ctx); err != nil {
			t.Fatal(err)
		}
	}
	h.reopen()
	return h
}

func (h *lab) change(t *testing.T, id string, enabled bool) string {
	t.Helper()
	p, err := h.Preview(t.Context(), id, enabled)
	if err != nil || p.Token == "" {
		t.Fatal(p, err)
	}
	state, err := h.Apply(t.Context(), p.Token)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Apply(t.Context(), p.Token); !errors.Is(err, lifecycle.ErrConflict) {
		t.Fatal("reused plan")
	}
	return state
}

func TestPlanFence(t *testing.T) {
	h := newLab(t, notes.Bundle, reports.Bundle)
	ctx := t.Context()
	for _, id := range []string{"iam", "platform", "reports"} {
		p, err := h.Preview(ctx, id, id == "reports")
		if err != nil || p.Token != "" || len(p.BlockedBy) == 0 {
			t.Fatal(p, err)
		}
	}
	if _, err := h.Preview(ctx, "unknown", true); !errors.Is(err, lifecycle.ErrNotInstalled) {
		t.Fatal(err)
	}
	for _, invalidate := range []func(){
		func() { h.now = h.now.Add(time.Minute) },
		func() { h.actor.Revision = "2" },
		func() { h.actor.Subject = "someone" },
	} {
		plan, err := h.Preview(ctx, "notes", true)
		if err != nil {
			t.Fatal(err)
		}
		invalidate()
		if _, err := h.Apply(ctx, plan.Token); !errors.Is(err, lifecycle.ErrConflict) {
			t.Fatal("stale token", err)
		}
	}
	h.change(t, "notes", true)
	stale, err := h.Preview(ctx, "reports", true)
	if err != nil {
		t.Fatal(err)
	}
	h.change(t, "notes", false)
	h.change(t, "notes", true)
	if _, err := h.Apply(ctx, stale.Token); !errors.Is(err, lifecycle.ErrConflict) {
		t.Fatal("provider changed")
	}
	h.change(t, "reports", true)
	p, err := h.Preview(ctx, "notes", false)
	if err != nil || !reflect.DeepEqual(p.BlockedBy, []string{"reports"}) || p.Token != "" {
		t.Fatal(p, err)
	}
}

func TestRestartDuringDrain(t *testing.T) {
	ctx := t.Context()
	h := newLab(t, notes.Bundle)
	h.change(t, "notes", true)
	sched := work.Schedule{ID: "schedule", Spec: work.Spec{Module: "notes", Kind: "tick", Recovery: work.Retry}, Every: time.Minute}
	if err := h.bus.Tick(ctx, sched); err != nil {
		t.Fatal(err)
	}
	stale, err := h.Preview(ctx, "notes", false)
	if err != nil {
		t.Fatal(err)
	}
	id, err := h.Start(ctx, "notes")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Apply(ctx, stale.Token); !errors.Is(err, lifecycle.ErrConflict) {
		t.Fatal("impact changed")
	}
	if state := h.change(t, "notes", false); state != lifecycle.Draining {
		t.Fatal(state)
	}
	h.reopen()
	if _, err := h.Start(ctx, "notes"); !errors.Is(err, work.ErrUnavailable) {
		t.Fatal("accepted while draining")
	}
	if err := h.Receipt(ctx, "notes", "wrong"); !errors.Is(err, lifecycle.ErrDenied) {
		t.Fatal("unsolicited receipt")
	}
	h.actor.Space = "west"
	if err := h.Receipt(ctx, "notes", id); !errors.Is(err, lifecycle.ErrDenied) {
		t.Fatal("foreign receipt")
	}
	h.actor.Space = "east"
	if err := h.Receipt(ctx, "notes", id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Page(ctx, "notes"); !errors.Is(err, work.ErrUnavailable) {
		t.Fatal("disabled page")
	}
	if _, err := h.bus.Submit(ctx, work.Trace{Space: "east", Actor: "a", Subject: "a", Target: "n", Cause: "x"}, sched.Spec); !errors.Is(err, work.ErrUnavailable) {
		t.Fatal("queue bypass")
	}
	if _, err := h.bus.Deliver(ctx, "notes", "updates", nil); !errors.Is(err, work.ErrUnavailable) {
		t.Fatal("subscription bypass")
	}
	for _, e := range []struct{ kind, name string }{{"tool", "search"}, {"permission", "read"}, {"listener", "listen"}, {"timer", "tick"}} {
		if err := h.Invoke(ctx, "notes", e.kind, e.name, nil); !errors.Is(err, work.ErrUnavailable) {
			t.Fatalf("%s bypass", e.kind)
		}
	}
	h.now = h.now.Add(time.Hour)
	h.change(t, "notes", true)
	if err := h.bus.Tick(ctx, sched); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := h.db.Read().QueryRow("SELECT count(*) FROM jobs").Scan(&n); err != nil || n != 0 {
		t.Fatal("replayed old timer")
	}
	if err := h.db.Read().QueryRow("SELECT received FROM sample_notes WHERE id=?", id).Scan(&n); err != nil || n != 1 {
		t.Fatal("lost data")
	}
}

func TestHTTPInstallParity(t *testing.T) {
	ctx := t.Context()
	minimal := newLab(t, notes.Bundle)
	full := newLab(t, notes.Bundle, reports.Bundle)
	var previous []module.Entry
	for _, h := range []*lab{minimal, full} {
		r := router(func() bool { return true })
		mountModules(r, h.Manager, nil)
		send := func(method, path, body string, status int) string {
			t.Helper()
			req := httptest.NewRequest(method, "/api/v1/modules/"+path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code != status {
				t.Fatalf("%s got %d %s", path, rec.Code, rec.Body.String())
			}
			return rec.Body.String()
		}
		send("GET", "reports/page", "", 404)
		send("POST", "notes/operations", "", 404)
		var p lifecycle.Impact
		if err := json.Unmarshal([]byte(send("POST", "notes/preview", `{"enable":true}`, 200)), &p); err != nil {
			t.Fatal(err)
		}
		send("POST", "apply", fmt.Sprintf(`{"token":%q}`, p.Token), 200)
		if !strings.Contains(send("GET", "notes/page", "", 200), "/lab/notes") {
			t.Fatal("page missing")
		}
		got, err := h.Entries(ctx)
		if err != nil || len(got) != 10 {
			t.Fatal(got, err)
		}
		if previous != nil && !reflect.DeepEqual(previous, got) {
			t.Fatal("different surfaces")
		}
		previous = got
		h.actor.Subject = ""
		send("GET", "notes/page", "", 403)
		send("POST", "notes/operations", "", 403)
	}
}

func TestWorkerDrain(t *testing.T) {
	for _, lost := range []bool{false, true} {
		t.Run(fmt.Sprint("lost=", lost), func(t *testing.T) {
			ctx := t.Context()
			h := newLab(t, notes.Bundle)
			h.change(t, "notes", true)
			trace := work.Trace{Actor: "a", Subject: "a", Space: "east", Target: "item", Cause: "work"}
			id, err := h.bus.Submit(ctx, trace, work.Spec{Module: "notes", Kind: "collect", Recovery: work.Retry})
			if err != nil {
				t.Fatal(err)
			}
			if p, err := h.Preview(ctx, "notes", false); err != nil || p.Waiting != 1 || p.Token != "" {
				t.Fatal(p, err)
			}
			j, err := h.bus.Claim(ctx, "w", time.Minute)
			if err != nil || j.ID != id {
				t.Fatal(j, err)
			}
			if state := h.change(t, "notes", false); state != lifecycle.Draining {
				t.Fatal(state)
			}
			if lost {
				h.now = h.now.Add(time.Minute)
				h.reopen()
				if _, err := h.bus.Claim(ctx, "w2", time.Minute); !errors.Is(err, sql.ErrNoRows) {
					t.Fatal("replayed lost job", err)
				}
				report, err := h.bus.Report(ctx)
				if err != nil || len(report.Pending) != 1 || report.Pending[0].State != "review" {
					t.Fatal(report, err)
				}
				if err := h.bus.Reconcile(ctx, report.Pending[0], false); err != nil {
					t.Fatal(err)
				}
			} else if err := h.bus.Finish(ctx, j, nil); err != nil {
				t.Fatal(err)
			}
			w := work.NewWorker(h.bus)
			w.AfterCycle = h.Recover
			w.OnError = func(err error) { t.Fatal(err) }
			w.Cycle(ctx)
			p, err := h.Preview(ctx, "notes", true)
			if err != nil || p.State != lifecycle.Disabled || p.Token == "" {
				t.Fatal(p, err)
			}
		})
	}
}

func TestExplicitAbandonment(t *testing.T) {
	ctx := t.Context()
	h := newLab(t, notes.Bundle)
	h.change(t, "notes", true)
	id, err := h.Start(ctx, "notes")
	if err != nil {
		t.Fatal(err)
	}
	report, err := h.bus.Report(ctx)
	if err != nil || len(report.Pending) != 1 || report.Pending[0].ID != id {
		t.Fatal(report, err)
	}
	item := report.Pending[0]
	if err := h.bus.Reconcile(ctx, item, false); !errors.Is(err, work.ErrReview) {
		t.Fatal(err)
	}
	h.change(t, "notes", false)
	if err := h.bus.Reconcile(ctx, item, true); !errors.Is(err, work.ErrReview) {
		t.Fatal("synthesized success")
	}
	if err := h.bus.Reconcile(ctx, item, false); err != nil {
		t.Fatal(err)
	}
	h.reopen()
	h.change(t, "notes", true)
	if err := h.Receipt(ctx, "notes", id); !errors.Is(err, lifecycle.ErrDenied) {
		t.Fatal("late success", err)
	}
}

func TestNoAuthorizer(t *testing.T) {
	ctx := t.Context()
	h := newLab(t, notes.Bundle)
	h.change(t, "notes", true)
	m, err := lifecycle.New(ctx, h.bus, []module.Bundle{platform.Bundle, iam.Bundle, notes.Bundle}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.List(ctx); !errors.Is(err, lifecycle.ErrDenied) {
		t.Fatal("open admin")
	}
	if _, err := m.Start(ctx, "notes"); !errors.Is(err, lifecycle.ErrDenied) {
		t.Fatal("open route")
	}
	if entries, err := m.Entries(ctx); err != nil || len(entries) > 0 {
		t.Fatal("leaked entries")
	}
}
