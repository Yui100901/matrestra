package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

func TestExistingContainerLifecycle(t *testing.T) {
	id := strings.Repeat("a", 64)
	var generation, writes atomic.Int32
	var running, removing, blocked, skipRestart atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.48/info":
			w.Write([]byte(`{"ID":"daemon","OSType":"linux","Architecture":"x86_64"}`))
		case "/v1.48/containers/" + id + "/json":
			x := container{ID: id, Name: "/old-app", Image: domain.Sum(nil), Mounts: []mounted{}}
			x.HostConfig.AutoRemove = removing.Load()
			x.Config.Env = []string{"PRIVATE=unprinted"}
			s := &x.State
			s.Status = "created"
			s.StartedAt, s.FinishedAt = "0001-01-01T00:00:00Z", "0001-01-01T00:00:00Z"
			s.Dead, s.OOMKilled, s.Paused, s.Restarting, s.Running, s.ExitCode = new(false), new(false), new(false), new(false), new(running.Load()), new(0)
			if n := generation.Load(); n != 0 {
				s.Status = "running"
				s.StartedAt = "2026-01-01T00:00:0" + string(rune('0'+n)) + "Z"
				if !*s.Running {
					s.Status, s.FinishedAt = "exited", "2026-01-01T01:00:00Z"
				}
			}
			json.NewEncoder(w).Encode(x)
		default:
			if r.Method != "POST" {
				t.Error(r.Method)
				w.WriteHeader(400)
				return
			}
			writes.Add(1)
			switch r.URL.RequestURI() {
			case "/v1.48/containers/" + id + "/restart?t=15":
				if !skipRestart.Load() {
					generation.Add(1)
				}
			case "/v1.48/containers/" + id + "/start":
				generation.Add(1)
				running.Store(true)
			case "/v1.48/containers/" + id + "/stop?t=15":
				running.Store(false)
			default:
				t.Error(r.URL)
			}
			w.WriteHeader(204)
		}
	}))
	defer srv.Close()
	client, err := Open(t.Context(), "/run/docker.sock", func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}, Identity{"daemon", "linux/amd64"}, func(context.Context) error {
		if blocked.Load() {
			return ErrUnsafe
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	plan := func(action string) Process {
		p, err := client.PlanControl(t.Context(), id, action)
		if err != nil {
			t.Fatal(action, err)
		}
		raw, _ := json.Marshal(p)
		if strings.Contains(string(raw), "PRIVATE") || p.Name != "old-app" {
			t.Fatalf("invalid projection")
		}
		return p
	}
	apply := func(action, status string) {
		got, err := client.Control(t.Context(), plan(action), action)
		if err != nil || got != status {
			t.Fatal(action, got, err)
		}
	}
	for _, action := range []string{"stop", "restart", "delete", "start?x=1"} {
		if _, err := client.PlanControl(t.Context(), id, action); err == nil {
			t.Fatal(action)
		}
	}
	apply("start", "running")
	stale := plan("stop")
	apply("restart", "running")
	if _, err := client.Control(t.Context(), stale, "stop"); !errors.Is(err, ErrProcessChanged) {
		t.Fatal(err)
	}
	blocked.Store(true)
	if _, err := client.Control(t.Context(), plan("stop"), "stop"); err == nil || writes.Load() != 2 {
		t.Fatal("revoked action sent")
	}
	blocked.Store(false)
	removing.Store(true)
	if _, err := client.PlanControl(t.Context(), id, "stop"); err == nil {
		t.Fatal("unsafe auto-removal allowed")
	}
	removing.Store(false)
	skipRestart.Store(true)
	if _, err := client.Control(t.Context(), plan("restart"), "restart"); !errors.Is(err, ErrReply) {
		t.Fatal("unverified restart")
	}
	apply("stop", "exited")
	apply("start", "running")
}

func TestPublicPortProjection(t *testing.T) {
	var x container
	if err := json.Unmarshal([]byte(`{"NetworkSettings":{"Ports":{"80/tcp":[{"HostIp":"0.0.0.0","HostPort":"8080"},{"HostIp":"::","HostPort":"8080"}],"private":[{"HostIp":"0.0.0.0","HostPort":"1234"}],"443/tcp":[{"HostIp":"::","HostPort":"secret"}]}}}`), &x); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(x.published(), []string{"0.0.0.0:8080 → 80/tcp", "[::]:8080 → 80/tcp"}) {
		t.Fatal(x.published())
	}
}
