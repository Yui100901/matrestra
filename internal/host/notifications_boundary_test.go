package host

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/notifications"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/store"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/go-chi/chi/v5"
)

func TestNotificationCorePackage(t *testing.T) {
	if len(installed()) != 2 {
		t.Skip("requires the core package")
	}
	for _, e := range api.Endpoints {
		if strings.HasPrefix(e.Path, "/api/v1/notifications/") {
			t.Fatal("core package exposes mail endpoints")
		}
	}
	h := newLab(t)
	r := chi.NewRouter()
	w := work.NewWorker(h.bus)
	if err := mountFeatures(t.Context(), r, newAccounts(t, h), startup{master: h.key, worker: w}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/notifications/smtp", nil))
	if rec.Code != http.StatusNotFound || len(w.Timers) != 0 {
		t.Fatal("optional module loaded in core", rec.Code, len(w.Timers))
	}
}

func TestNotificationAssemblyBoundary(t *testing.T) {
	ctx := t.Context()
	core := newLab(t, vault.Bundle)
	var n int
	if err := core.db.Read().QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name GLOB 'notification_*'").Scan(&n); err != nil || n != 0 {
		t.Fatal("unexpected mail storage", n, err)
	}
	if _, err := core.Preview(ctx, "notifications", true); !errors.Is(err, lifecycle.ErrNotInstalled) {
		t.Fatal("unexpected mail module", err)
	}
	// Replacing an installed package with the narrower build must not
	// silently drop, archive or bypass the existing migration history.
	if notifications.Bundle.Retainable {
		t.Fatal("review notification archive policy before enabling it")
	}
	var schemas []store.Schema
	for _, b := range core.bundles {
		d, err := module.Parse(b.Manifest)
		if err != nil {
			t.Fatal(err)
		}
		schemas = append(schemas, store.Schema{Definition: d, Files: b.Migrations})
	}
	installed := newLab(t, vault.Bundle, notifications.Bundle)
	if err := installed.db.Migrate(ctx, schemas); !errors.Is(err, store.ErrMigration) {
		t.Fatal("narrow install on existing mail database", err)
	}
	installed.reopen()
}
