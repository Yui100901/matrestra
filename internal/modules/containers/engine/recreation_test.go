package engine

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

func recreateState(status string) state {
	zero, running, off := 0, status == "running", false
	blank := "0001-01-01T00:00:00Z"
	s := state{Status: status, Running: &running, ExitCode: &zero, Paused: &off, Restarting: &off, Dead: &off, OOMKilled: &off,
		StartedAt: blank, FinishedAt: blank}
	if status != "created" {
		s.StartedAt = time.Now().Add(-time.Second).UTC().Format(time.RFC3339Nano)
	}
	if status == "exited" {
		s.FinishedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	return s
}

func TestRecreationHandoff(t *testing.T) {
	for _, mode := range []string{"running", "stopped", "reject-start"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			oldID, nextID := strings.Repeat("a", 64), strings.Repeat("b", 64)
			desired := domain.Sum([]byte("v2"))
			before := "running"
			if mode == "stopped" {
				before = "exited"
			}
			old := container{ID: oldID, Image: domain.Sum([]byte("v1")), Name: "orders", State: recreateState(before), Mounts: []mounted{}}
			old.HostConfig.NetworkMode = "bridge"
			old.Config.User = "1000"
			old.Config.Env = []string{"DATABASE_PASSWORD=private"}
			old.Config.Cmd = []string{"/usr/bin/orders"}
			all := map[string]*container{old.ID: &old}
			var lock sync.Mutex
			writes := 0
			docker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				lock.Lock()
				defer lock.Unlock()
				reply := json.NewEncoder(w)
				if r.Method == "DELETE" {
					t.Error("handoff must never delete anything")
					w.WriteHeader(400)
					return
				}
				if r.Method != "GET" {
					writes++
				}
				switch r.URL.Path {
				case "/v1.48/info":
					reply.Encode(map[string]string{"ID": "engine", "OSType": "linux", "Architecture": "amd64"})
				case "/v1.48/images/" + desired + "/json":
					reply.Encode(ImageInfo{ID: desired, OS: "linux", Architecture: "amd64"})
				case "/v1.48/containers/create":
					var q replacement
					if json.NewDecoder(r.Body).Decode(&q) != nil || q.Image != desired || len(q.Env) != 1 || q.Env[0] != "DATABASE_PASSWORD=private" || q.User != "1000" ||
						len(q.Cmd) != 1 || q.Cmd[0] != "/usr/bin/orders" || old.State.Status != before {
						t.Error("candidate settings or previous instance")
						w.WriteHeader(400)
						return
					}
					x := container{ID: nextID, Name: r.URL.Query().Get("name"), Image: q.Image, State: recreateState("created"), Mounts: []mounted{}, HostConfig: q.HostConfig}
					x.Config.Runtime = q.Runtime
					all[x.ID] = &x
					reply.Encode(map[string]string{"Id": x.ID})
				default:
					id, op, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/v1.48/containers/"), "/")
					x := all[id]
					if x == nil {
						for _, v := range all {
							if v.Name == id {
								x = v
							}
						}
					}
					if x == nil {
						w.WriteHeader(http.StatusNotFound)
						return
					}
					switch op {
					case "json":
						reply.Encode(x)
					case "rename":
						x.Name = r.URL.Query().Get("name")
					case "stop":
						x.State = recreateState("exited")
					case "start":
						if mode == "reject-start" && id == nextID {
							w.WriteHeader(409)
							return
						}
						x.State = recreateState("running")
					default:
						t.Error(r.URL)
						w.WriteHeader(400)
					}
				}
			}))
			defer docker.Close()
			c, err := Open(ctx, "/run/docker.sock", func(ctx context.Context, _, _ string) (net.Conn, error) {
				return new(net.Dialer).DialContext(ctx, "tcp", docker.Listener.Addr().String())
			}, Identity{"engine", "linux/amd64"}, func(context.Context) error { return nil })
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			op := strings.Repeat("Z", 26)
			if _, _, _, err = c.PlanRecreation(ctx, op, old.ID, desired, "999"); err == nil {
				t.Fatal("runtime user override ignored")
			}
			p, summary, _, err := c.PlanRecreation(ctx, op, old.ID, desired, "1000")
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal([]any{p, summary})
			if strings.Contains(string(raw), "DATABASE_PASSWORD") || strings.Contains(string(raw), "private") {
				t.Fatal("leaked environment")
			}
			stale := p
			stale.Generation = ""
			if c.Recreate(ctx, &stale) != ErrProcessChanged || writes != 0 {
				t.Fatal("stale preview caused write")
			}
			err = c.Recreate(ctx, &p)
			if mode == "reject-start" {
				if err != ErrRestored {
					t.Fatal("missing rollback", err)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				p.Replacement, err = c.PlanRecovery(ctx, p)
				if err != nil {
					t.Fatal(err)
				}
				altered := p
				altered.Replacement = "invalid"
				if c.Recover(ctx, altered) != ErrProcessChanged {
					t.Fatal("ignored candidate drift")
				}
				if err = c.Recover(ctx, p); err != nil {
					t.Fatal("restore", err)
				}
				if _, err = c.PlanRecovery(ctx, p); err == nil {
					t.Fatal("stale handoff replay")
				}
			}
			lock.Lock()
			defer lock.Unlock()
			if old.Name != "orders" || old.State.Status != before || all[nextID].Name != p.CandidateName || all[nextID].State.Status == "running" {
				t.Fatal("expected both containers with original name and running state restored")
			}
		})
	}
}
