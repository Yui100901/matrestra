package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

// A synchronous in-memory Engine API. Nothing in these tests can open a Unix
// socket, consult a Docker context or reach a network endpoint.
type composeLab struct {
	t                        *testing.T
	c                        *Client
	live                     map[string]*container
	volumes                  map[string]volume
	network                  composeNetwork
	writes                   []string
	badHealth                string
	guards, last, seq, clock int
	noCheck, denied, lost    bool
	omitVolume               bool
	after                    func(string, *container) bool
}

func newComposeLab(t *testing.T) (*composeLab, ComposePlan) {
	t.Helper()
	f := &composeLab{t: t, live: map[string]*container{}, volumes: map[string]volume{}}
	f.c = &Client{host: Identity{"fake", "linux/amd64"}, http: &http.Client{Transport: f}, guard: func(context.Context) error {
		f.guards++
		if f.denied {
			return ErrProcessChanged
		}
		return nil
	}}
	id := domain.Sum([]byte("pinned application"))
	plan := ComposePlan{Operation: strings.Repeat("A", 26), Project: "project", Stack: "sample", RuntimeUser: "1200:1200", Services: []ComposeService{
		{Name: "db", Image: id, Volumes: []string{"owned-data:/data:rw"}, Environment: []string{"SETTING=private-value"}},
		{Name: "web", Image: id, Depends: map[string]string{"db": "service_healthy"}, Ports: []string{"8888:8080"}},
	}}
	f.volumes["owned-data"] = volume{Name: "owned-data", Scope: "local", Driver: "local", Mountpoint: "/test/owned-data", CreatedAt: "2026-01-01",
		Labels: map[string]string{composeManagerLabel: "1", composeProjectLabel: plan.Project, composeStackLabel: plan.Stack}}
	f.network = composeNetwork{ID: strings.Repeat("c", 64), Name: plan.NetworkName(), Scope: "local", Driver: "bridge", Labels: plan.reservation(), Containers: map[string]json.RawMessage{}}
	return f, plan
}

func (f *composeLab) now() string {
	f.clock++
	return time.Unix(1700000000+int64(f.clock), 0).UTC().Format(time.RFC3339Nano)
}

func (f *composeLab) image(id string) ImageInfo {
	img := ImageInfo{ID: id, OS: "linux", Architecture: "amd64"}
	img.Config.Entrypoint = []string{"/app"}
	if !f.noCheck {
		img.Config.Healthcheck = &domain.Healthcheck{Test: []string{"CMD", "/app", "health"}}
	}
	return img
}

func (f *composeLab) RoundTrip(req *http.Request) (*http.Response, error) {
	reply := func(status int, value any) (*http.Response, error) {
		b, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(string(b))), ContentLength: int64(len(b))}, nil
	}
	missing := func() (*http.Response, error) { return reply(404, nil) }
	if f.lost {
		return nil, io.ErrClosedPipe
	}
	path := strings.TrimPrefix(req.URL.Path, "/v1.48/")
	if req.URL.Host != "docker" || path == req.URL.Path {
		f.t.Fatalf("unexpected URL %s", req.URL)
	}
	if req.Method == "GET" {
		switch {
		case path == "info":
			return reply(200, map[string]string{"Id": "fake", "Architecture": "amd64", "OSType": "linux"})
		case strings.HasPrefix(path, "images/"):
			id := strings.TrimSuffix(strings.TrimPrefix(path, "images/"), "/json")
			if !domain.Digest(id) {
				f.t.Fatal("lookup by tag")
			}
			return reply(200, f.image(id))
		case strings.HasPrefix(path, "networks/"):
			if f.network.Name == "" || strings.TrimPrefix(path, "networks/") != f.network.Name {
				return missing()
			}
			return reply(200, f.network)
		case path == "volumes":
			all := []volume{}
			for _, v := range f.volumes {
				if f.omitVolume {
					continue
				}
				all = append(all, v)
			}
			return reply(200, map[string]any{"Volumes": all})
		case strings.HasPrefix(path, "volumes/"):
			v, ok := f.volumes[strings.TrimPrefix(path, "volumes/")]
			if !ok {
				return missing()
			}
			return reply(200, v)
		case path == "containers/json":
			if req.URL.RawQuery == "all=1" {
				rows := []map[string]string{}
				for id, x := range f.live {
					rows = append(rows, map[string]string{"ID": id, "State": x.State.Status})
				}
				return reply(200, rows)
			}
			var filter map[string][]string
			if req.URL.Query().Get("all") != "1" || json.Unmarshal([]byte(req.URL.Query().Get("filters")), &filter) != nil || len(filter["label"]) != 1 {
				f.t.Fatal("missing stack filter")
			}
			rows := []map[string]any{}
			for _, x := range f.live {
				if composeStackLabel+"="+x.Config.Labels[composeStackLabel] == filter["label"][0] {
					rows = append(rows, map[string]any{"Id": x.ID, "Labels": x.Config.Labels})
				}
			}
			return reply(200, rows)
		case strings.HasPrefix(path, "containers/") && strings.HasSuffix(path, "/json"):
			id := strings.TrimSuffix(strings.TrimPrefix(path, "containers/"), "/json")
			for _, x := range f.live {
				if x.Name == id || x.ID == id {
					return reply(200, x)
				}
			}
			return missing()
		}
	}
	if f.guards <= f.last || f.denied {
		f.t.Fatal("unguarded write")
	}
	f.last = f.guards
	if path == "networks/create" && req.Method == "POST" {
		var n composeNetwork
		if json.NewDecoder(req.Body).Decode(&n) != nil || n.Driver != "bridge" || n.Name == "" || f.network.ID != "" {
			f.t.Fatal("network request")
		}
		n.Containers = map[string]json.RawMessage{}
		n.ID, n.Scope = strings.Repeat("c", 64), "local"
		f.network = n
		f.writes = append(f.writes, "network")
		return reply(201, n)
	}
	if path == "volumes/create" && req.Method == "POST" {
		var v volume
		if json.NewDecoder(req.Body).Decode(&v) != nil || v.Name == "" || v.Driver != "local" || f.volumes[v.Name].Name != "" {
			f.t.Fatal("volume request")
		}
		v.Scope, v.Mountpoint, v.CreatedAt = "local", "/test/"+v.Name, f.now()
		f.volumes[v.Name] = v
		f.writes = append(f.writes, "volume")
		return reply(201, v)
	}
	var action string
	var x *container
	if path == "containers/create" && req.Method == "POST" {
		var q composeLaunch
		if json.NewDecoder(req.Body).Decode(&q) != nil || q.User != "1200:1200" || q.HostConfig.Privileged || len(q.HostConfig.Binds) > 0 ||
			q.HostConfig.NetworkMode != f.network.Name && q.HostConfig.NetworkMode != "none" || req.URL.Query().Get("platform") != "linux/amd64" {
			f.t.Fatal("unsafe create")
		}
		f.seq++
		id := fmt.Sprintf("%064x", f.seq)
		action = "create"
		x = &container{ID: id, Name: req.URL.Query().Get("name"), Image: q.Image, HostConfig: q.HostConfig, Mounts: []mounted{}}
		x.Config.Runtime = f.image(q.Image).Config.Runtime
		x.Config.Labels, x.Config.Env, x.Config.Image, x.Config.User = q.Labels, q.Env, q.Image, q.User
		if q.HostConfig.NetworkMode != "none" {
			ep := q.NetworkingConfig.EndpointsConfig[f.network.Name]
			if ep.NetworkID != f.network.ID || len(ep.Aliases) != 1 || ep.Aliases[0] != q.Labels[composeServiceLabel] {
				f.t.Fatal("network alias")
			}
			body, _ := json.Marshal(ep)
			x.NetworkSettings.Networks = map[string]json.RawMessage{f.network.Name: body}
		}
		for _, m := range q.HostConfig.Mounts {
			if m.Type != "volume" || !m.VolumeOptions.NoCopy {
				f.t.Fatal("not a no-copy named volume")
			}
			v := f.volumes[m.Source]
			rw := !m.ReadOnly
			x.Mounts = append(x.Mounts, mounted{Name: m.Source, Type: "volume", Source: v.Mountpoint, Driver: "local", Destination: m.Target, RW: &rw})
		}
		running, off, code := false, false, 0
		zero := time.Time{}.Format(time.RFC3339Nano)
		x.State = state{Status: "created", Running: &running, StartedAt: zero, FinishedAt: zero, Paused: &off, Restarting: &off, Dead: &off, OOMKilled: &off, ExitCode: &code}
		f.live[id] = x
	} else {
		id, method, _ := strings.Cut(strings.TrimPrefix(path, "containers/"), "/")
		x = f.live[id]
		if x == nil || x.ID != id || !domain.ContainerID.MatchString(id) {
			f.t.Fatalf("write not bound to immutable ID %s", path)
		}
		action = method
		if req.Method == "DELETE" {
			if method != "" || req.URL.RawQuery != "" || x.State.Status == "running" {
				f.t.Fatal("forced or unsafe removal")
			}
			delete(f.live, id)
			action = "delete"
		} else if req.Method == "POST" {
			switch action {
			case "rename":
				x.Name = req.URL.Query().Get("name")
			case "start":
				if x.HostConfig.NetworkMode != "none" {
					f.network.Containers[x.ID] = json.RawMessage("{}")
				}
				*x.State.Running = true
				x.State.Status, x.State.StartedAt = "running", f.now()
				if x.Config.Healthcheck != nil {
					x.State.Health.Status = "healthy"
					if x.Name == f.badHealth {
						x.State.Health.Status = "unhealthy"
						f.badHealth = ""
					}
				}
				x.NetworkSettings.Ports = map[string][]struct{ HostIP, HostPort string }{}
				for key, list := range x.HostConfig.PortBindings {
					for _, b := range list {
						x.NetworkSettings.Ports[key] = append(x.NetworkSettings.Ports[key], struct{ HostIP, HostPort string }{b.HostIP, b.HostPort})
					}
				}
			case "stop":
				delete(f.network.Containers, x.ID)
				*x.State.Running = false
				x.State.Status, x.State.FinishedAt = "exited", f.now()
				x.NetworkSettings.Ports = nil
			default:
				f.t.Fatalf("unexpected mutation %s", path)
			}
		} else {
			f.t.Fatalf("unexpected request %s", req.URL)
		}
	}
	f.writes = append(f.writes, action+":"+x.Config.Labels[composeServiceLabel]+":"+x.Config.Labels[ownerKey][:1])
	if f.after != nil && f.after(action, x) {
		return nil, io.ErrUnexpectedEOF
	}
	if action == "create" {
		return reply(201, map[string]string{"Id": x.ID})
	}
	return reply(200, nil)
}
