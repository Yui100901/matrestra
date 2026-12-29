package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

func independentSample(id, name string) container {
	x := container{ID: strings.Repeat(id, 64), Name: name, Image: domain.Sum([]byte("sample")), Mounts: []mounted{}}
	x.State.Status = "exited"
	x.State.StartedAt, x.State.FinishedAt = "2026-01-01T00:00:01Z", "2026-01-01T01:00:00Z"
	x.State.Dead, x.State.OOMKilled, x.State.Paused = new(false), new(false), new(false)
	x.State.Restarting, x.State.Running, x.State.ExitCode = new(false), new(false), new(0)
	x.Config.Env = []string{"PRIVATE=hidden-value"}
	x.Config.Labels = map[string]string{}
	x.ownershipKnown, x.dependenciesKnown = true, true
	return x
}

func TestStandaloneDependencyEvidence(t *testing.T) {
	x := independentSample("a", "app")
	other := independentSample("b", "helper")
	free := func(a, b container) bool { return (inventory{all: []container{a, b}}).containerLinks().free(a) }
	if !free(x, other) {
		t.Fatal("unrelated peers")
	}
	for _, prefix := range []string{"io.matrestra.operation", "matrestra.owner", "com.docker.compose.project", "com.docker.swarm.service.name", "io.kubernetes.pod.name"} {
		y := x
		y.Config.Labels = map[string]string{prefix: ""}
		if free(y, other) {
			t.Fatal("accepted owner", prefix)
		}
	}
	for _, change := range []func(*container){
		func(c *container) { c.HostConfig.Links = []string{"/app:/helper/alias"} },
		func(c *container) { c.HostConfig.VolumesFrom = []string{"app:ro"} },
		func(c *container) { c.HostConfig.IpcMode = "container:" + x.ID },
		func(c *container) { c.HostConfig.NetworkMode = "container:" + x.ID[:12] },
		func(c *container) { c.HostConfig.PidMode = "container:app" },
		func(c *container) { c.dependenciesKnown = false },
		func(c *container) {
			c.NetworkSettings.Networks = map[string]json.RawMessage{"network": []byte(`{"Links":["app:alias"]}`)}
		},
		func(c *container) {
			c.NetworkSettings.Networks = map[string]json.RawMessage{"network": []byte("null")}
		},
	} {
		y := other
		change(&y)
		if free(x, y) || free(y, x) {
			t.Fatal("linked instance treated as independent")
		}
	}
	for _, change := range []func(*container){
		func(c *container) { c.HostConfig.AutoRemove = true },
		func(c *container) { c.State.Running = nil },
		func(c *container) { c.Name = "matrestra-old-instance" },
		func(c *container) { c.ownershipKnown = false },
	} {
		y := x
		change(&y)
		if free(y, other) {
			t.Fatal("unsafe candidate")
		}
	}
	raw, _ := json.Marshal(x)
	for _, field := range []string{"Labels", "AutoRemove", "Links", "PidMode", "Networks"} {
		var wire inspectedContainer
		if err := json.Unmarshal([]byte(strings.Replace(string(raw), `"`+field+`":`, `"unrecognized":`, 1)), &wire); err != nil || free(container(wire), other) {
			t.Fatal("incomplete reply", field, err)
		}
	}
}

func TestStandaloneActionsWithReadOnlyRecovery(t *testing.T) {
	x := independentSample("a", "original")
	id := x.ID
	var mu sync.Mutex
	var writes atomic.Int32
	var denied, suppress, removed atomic.Bool
	var linkOnRead atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		const prefix = "/v1.48/containers/"
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1.48/info":
			w.Write([]byte(`{"ID":"daemon","OSType":"linux","Architecture":"x86_64"}`))
		case r.Method == "GET" && r.URL.Path == "/v1.48/volumes":
			w.Write([]byte(`{"Volumes":[]}`))
		case r.Method == "GET" && r.URL.RequestURI() == prefix+"json?all=1":
			if removed.Load() {
				w.Write([]byte("[]"))
			} else {
				json.NewEncoder(w).Encode([]map[string]string{{"ID": id, "State": x.State.Status}})
			}
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, prefix) && strings.HasSuffix(r.URL.Path, "/json"):
			key := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, prefix), "/json")
			if removed.Load() || key != id && key != x.Name {
				w.WriteHeader(404)
			} else if key == id && linkOnRead.Load() > 0 && linkOnRead.Add(-1) == 0 {
				// A network link was added after the inventory scan while
				// the container's ID, state, mounts and start time stayed put.
				changed := x
				changed.NetworkSettings.Networks = map[string]json.RawMessage{"bridge": []byte(`{"Links":["peer:database"]}`)}
				json.NewEncoder(w).Encode(changed)
			} else {
				json.NewEncoder(w).Encode(x)
			}
		case r.Method == "POST" && r.URL.RequestURI() == prefix+id+"/rename?name=renamed":
			writes.Add(1)
			x.Name = "renamed"
			w.WriteHeader(204)
		case r.Method == "DELETE" && r.URL.RequestURI() == prefix+id:
			writes.Add(1)
			if !suppress.Load() {
				removed.Store(true)
			}
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.RequestURI())
			w.WriteHeader(400)
		}
	}))
	defer srv.Close()
	client, err := Open(t.Context(), "/run/docker.sock", func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}, Identity{"daemon", "linux/amd64"}, func(context.Context) error {
		if denied.Load() {
			return ErrUnsafe
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	plan := func(action, next string) Process {
		t.Helper()
		p, err := client.PlanStandalone(t.Context(), id, action, next)
		raw, _ := json.Marshal(p)
		if err != nil || strings.Contains(string(raw), "hidden-value") {
			t.Fatal("unsafe preview", err)
		}
		return p
	}
	for _, name := range []string{"original", "../app", "invalid?name", "matrestra-next-item", id, ""} {
		if _, err := client.PlanStandalone(t.Context(), id, "rename", name); err == nil {
			t.Fatal("accepted", name)
		}
	}
	before := plan("remove_container", "")
	linkOnRead.Store(2)
	if _, err := client.Standalone(t.Context(), before, "remove_container", "", false); !errors.Is(err, ErrProcessChanged) || writes.Load() != 0 {
		t.Fatal("ignored a new network dependency during the last inspection", err, writes.Load())
	}
	mu.Lock()
	x.State.Status, x.State.Running = "running", new(true)
	mu.Unlock()
	if _, err := client.PlanStandalone(t.Context(), id, "remove_container", ""); err == nil {
		t.Fatal("accepted running container")
	}
	if _, err := client.Standalone(t.Context(), before, "remove_container", "", false); !errors.Is(err, ErrProcessChanged) {
		t.Fatal("accepted changed state", err)
	}
	rename := plan("rename", "renamed")
	linkOnRead.Store(2)
	if _, err := client.Standalone(t.Context(), rename, "rename", "renamed", false); !errors.Is(err, ErrProcessChanged) || writes.Load() != 0 {
		t.Fatal("renamed after a dependency change", err, writes.Load())
	}
	denied.Store(true)
	if _, err := client.Standalone(t.Context(), rename, "rename", "renamed", false); err == nil || writes.Load() != 0 {
		t.Fatal("revoked dispatch", err)
	}
	denied.Store(false)
	for _, lookup := range []bool{false, true} {
		if status, err := client.Standalone(t.Context(), rename, "rename", "renamed", lookup); err != nil || status != "running" || writes.Load() != 1 {
			t.Fatal("rename", err, status)
		}
	}
	mu.Lock()
	x.State.Status, x.State.Running = "exited", new(false)
	mu.Unlock()
	p := plan("remove_container", "")
	suppress.Store(true)
	for _, lookup := range []bool{false, true} {
		if _, err := client.Standalone(t.Context(), p, "remove_container", "", lookup); !errors.Is(err, ErrReply) || writes.Load() != 2 {
			t.Fatal("trusted an unverified deletion", err)
		}
	}
	suppress.Store(false)
	for _, lookup := range []bool{false, true} {
		if status, err := client.Standalone(t.Context(), p, "remove_container", "", lookup); err != nil || status != "removed" || writes.Load() != 3 {
			t.Fatal("delete", status, err)
		}
	}
}
