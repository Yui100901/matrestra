package host

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

func TestComposition(t *testing.T) {
	defs, err := Definitions()
	if err != nil || len(defs) < 2 || defs[0].ID != "platform" {
		t.Fatal(defs, err)
	}
	r := router(func() bool { return false })
	r.Get("/panic", func(http.ResponseWriter, *http.Request) { panic("CANARY") })
	ids := map[string]bool{}
	for _, tc := range []struct {
		method, path string
		status       int
		code         string
	}{
		{"GET", "/healthz", 200, ""}, {"GET", "/readyz", 503, "unavailable"}, {"POST", "/healthz", 405, "method_not_allowed"},
		{"GET", "/api/legacy", 404, "not_found"}, {"GET", "/panic", 500, "internal_error"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set(httpx.RequestID, "CANARY")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		id := rec.Header().Get(httpx.RequestID)
		if rec.Code != tc.status || id == "" || id == "CANARY" || ids[id] || strings.Contains(rec.Body.String(), "CANARY") {
			t.Fatal(rec)
		}
		ids[id] = true
		if tc.code != "" {
			var p api.Problem
			if json.Unmarshal(rec.Body.Bytes(), &p) != nil || p.RequestID != id || p.Code != tc.code {
				t.Fatal(rec)
			}
		}
	}
}

// A request in progress must finish after cancellation but before run returns.
func TestOrderlyShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	started, draining, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-draining:
			_, _ = io.WriteString(w, "finished")
		case <-r.Context().Done():
		}
	})
	go func() { done <- run(ctx, ln, h, func() { close(draining) }) }()
	go func() {
		select {
		case <-started:
			cancel()
		case <-ctx.Done():
		}
	}()
	res, err := (&http.Client{Timeout: 5 * time.Second}).Get("http://" + ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	got, err := io.ReadAll(res.Body)
	if err != nil || string(got) != "finished" {
		t.Fatal(string(got), err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
