package model

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai/agent"
)

func testCatalog(t *testing.T, handler http.HandlerFunc) (*Catalog, []api.AssistantModel) {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	data, _ := json.Marshal([]entry{{"a", "small", server.URL + "/a", 150}, {"b", "backup", server.URL + "/b", 1000}})
	c, err := New(string(data), roots)
	if err != nil {
		t.Fatal(err)
	}
	picked, err := c.Select(api.AssistantOrder{Catalog: c.Revision(), IDs: []string{"a", "b"}, BudgetMS: 1500})
	if err != nil {
		t.Fatal(err)
	}
	return c, picked
}

func TestHostCatalog(t *testing.T) {
	for _, raw := range []string{"null", "[{}]", "[]{}", "{",
		`[{"id":"api","model":"local","endpoint":"http://127.0.0.1/chat","timeoutMs":600}]`,
		`[{"id":"api","model":"x","endpoint":"https://name:pwd@test/chat","timeoutMs":600}]`,
		`[{"id":"api","model":"x","endpoint":"https://test/chat?x=y","timeoutMs":600}]`,
		`[{"id":"api","model":"x","endpoint":"https://test/chat","timeoutMs":600,"key":"clear"}]`,
		`[{"id":"a","model":"x","endpoint":"https://test/chat","timeoutMs":600},{"id":"a","model":"y","endpoint":"https://test/chat","timeoutMs":900}]`,
	} {
		if c, e := New(raw, nil); c != nil || e != ErrConfiguration {
			t.Error("invalid catalog accepted")
		}
	}
	c, models := testCatalog(t, func(http.ResponseWriter, *http.Request) {})
	for _, order := range []api.AssistantOrder{
		{IDs: []string{"a"}, BudgetMS: 1000},
		{IDs: []string{"b", "b"}, BudgetMS: 1000, Catalog: c.Revision()},
		{IDs: []string{"c"}, BudgetMS: 1000, Catalog: c.Revision()},
		{IDs: []string{"a"}, BudgetMS: 0, Catalog: c.Revision()},
		{IDs: []string{"a"}, BudgetMS: 25001, Catalog: c.Revision()},
	} {
		if _, err := c.Select(order); err == nil {
			t.Fatal("bad priority")
		}
	}
	if _, err := c.Select(api.AssistantOrder{IDs: []string{}, BudgetMS: 1000, Catalog: c.Revision()}); err != nil {
		t.Fatal(err)
	}
	models[0].ID = "b"
	if c.Models()[0].ID != "a" {
		t.Fatal("aliased catalog")
	}
}

const reply = `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"recovered"}}]}`

func TestTLSFailover(t *testing.T) {
	const key = "adapter-never-receives-this-fixture"
	for _, tc := range []struct {
		fail     int
		expected string
		retry    bool
	}{
		{429, "quota", true}, {503, "unavailable", true}, {504, "timeout", true},
		{401, "denied", false}, {403, "denied", false}, {302, "invalid", false}, {400, "invalid", false},
	} {
		t.Run(http.StatusText(tc.fail), func(t *testing.T) {
			var hits atomic.Int32
			c, models := testCatalog(t, func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				body, _ := io.ReadAll(r.Body)
				if r.Header.Get("Authorization") != "Bearer "+key || r.Method != "POST" || !strings.Contains(string(body), "messages") || strings.Contains(string(body), key) {
					t.Error("transport framing")
				}
				if r.URL.Path == "/a" {
					w.Header().Set("Location", "/b")
					w.WriteHeader(tc.fail)
					_, _ = io.WriteString(w, "raw-debug")
					return
				}
				_, _ = io.WriteString(w, reply)
			})
			// Keep transport tests independent of the timeout test on slow CI machines.
			models[0].TimeoutMS = 2000
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			answer, history, err := Run(ctx, models, func(slot context.Context, m api.AssistantModel) (string, error) {
				return c.Complete(slot, m, agent.Prompt{System: "diagnose", User: "status"}, []byte(key))
			})
			if len(history) == 0 || history[0].State != tc.expected {
				t.Fatalf("history %+v %v", history, err)
			}
			if tc.retry {
				if answer != "recovered" || len(history) != 2 || hits.Load() != 2 || err != nil {
					t.Fatal(history, err)
				}
			} else if answer != "" || err == nil || len(history) != 1 || hits.Load() != 1 || strings.Contains(err.Error(), "raw-debug") {
				t.Fatal(history, err)
			}
		})
	}
}

func TestFrozenTurnAndSharedDeadline(t *testing.T) {
	_, models := testCatalog(t, func(http.ResponseWriter, *http.Request) {})
	ctx, cancel := context.WithTimeout(t.Context(), 600*time.Millisecond)
	defer cancel()
	total, _ := ctx.Deadline()
	text, history, err := Run(ctx, models, func(slot context.Context, m api.AssistantModel) (string, error) {
		if m.ID == "a" {
			models[1].ID = "substituted"
			<-slot.Done()
			return "too late", nil
		}
		if end, ok := slot.Deadline(); !ok || end.After(total) || m.ID != "b" {
			t.Fatal("budget or order reset")
		}
		return "ok", nil
	})
	if text != "ok" || err != nil || len(history) != 2 || history[0].State != "timeout" {
		t.Fatal(history, err)
	}
	for _, failure := range []error{ErrQuota, ErrTransient, ErrTimeout, errors.New("role revoked")} {
		out, h, e := Run(ctx, models, func(context.Context, api.AssistantModel) (string, error) { return "ignore", failure })
		if out != "" || e == nil {
			t.Fatal("failed text retained")
		}
		if failure.Error() == "role revoked" {
			if len(h) != 1 || e != failure {
				t.Fatal(h, e)
			}
		} else if len(h) != 2 || !errors.Is(e, ErrTransient) {
			t.Fatal(h, e)
		}
	}
}

func TestInvalidProviderOutputs(t *testing.T) {
	secret := "unique-model-credential"
	for _, body := range []string{
		strings.Replace(reply, "recovered", secret, 1),
		strings.Replace(reply, `"content"`, `"tool_calls":[{}],"content"`, 1),
		strings.Replace(reply, "stop", "length", 1),
		strings.Repeat("x", (512<<10)+1),
		reply + reply, "{}",
	} {
		c, models := testCatalog(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) })
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		result, err := c.Complete(ctx, models[0], agent.Prompt{}, []byte(secret))
		cancel()
		if result != "" || !errors.Is(err, ErrInvalid) {
			t.Fatal("unexpected acceptance", err)
		}
	}
}

func TestCancelledTurnNeverAdvances(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	_, models := testCatalog(t, func(http.ResponseWriter, *http.Request) {})
	text, h, err := Run(ctx, models, func(ctx context.Context, m api.AssistantModel) (string, error) {
		cancel()
		return "stale", ErrTransient
	})
	if text != "" || !errors.Is(err, context.Canceled) || len(h) != 1 || h[0].State != "interrupted" {
		t.Fatal(h, err)
	}
}
