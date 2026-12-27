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

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

func TestLaunchInputs(t *testing.T) {
	for _, bad := range []Launch{
		{Ports: []string{"192.168.0.1:8080:80"}}, {Ports: []string{"80:80", "0.0.0.0:80:81"}}, {Ports: []string{"70000:80"}},
		{Volumes: []string{"/etc:/files:rw"}}, {Volumes: []string{"data:/proc:ro"}}, {Volumes: []string{"data:/store:ro", "other:/store/db:rw"}},
		{Environment: []string{"A=B", "A=C"}}, {Environment: []string{"KEY=abc\nOTHER=abc"}},
	} {
		if bad.Valid() {
			t.Fatal("invalid port, mount or variable accepted")
		}
	}
	if !(Launch{Ports: []string{"8080:80", "0.0.0.0:9000:9000/udp"}, Environment: []string{"KEY=VALUE=a"}, Volumes: []string{"data:/store:rw"}}).Valid() {
		t.Fatal("valid launch blocked")
	}
}

func TestLaunchCreateAndOptionalStart(t *testing.T) {
	for _, start := range []bool{false, true} {
		t.Run(map[bool]string{true: "start", false: "create"}[start], func(t *testing.T) {
			ctx := t.Context()
			var lock sync.Mutex
			var writes int
			var config launchRequest
			id := strings.Repeat("a", 64)
			target := Target{Operation: strings.Repeat("B", 26), Name: "orders", Digest: domain.Sum([]byte("web")), RuntimeUser: "1000"}
			opt := Launch{Start: start, Ports: []string{"8080:80/tcp"}, Volumes: []string{"data:/store:ro"}, Environment: []string{"APP=web"}}
			docker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				lock.Lock()
				defer lock.Unlock()
				reply := json.NewEncoder(w)
				switch r.URL.Path {
				case "/v1.48/info":
					reply.Encode(map[string]string{"ID": "engine", "OSType": "linux", "Architecture": "amd64"})
				case "/v1.48/images/" + target.Digest + "/json":
					img := ImageInfo{ID: target.Digest, OS: "linux", Architecture: "amd64"}
					img.Config.Cmd = []string{"/app"}
					img.Config.Volumes = map[string]struct{}{"/store": {}}
					reply.Encode(img)
				case "/v1.48/volumes/data":
					reply.Encode(volume{Name: "data", Driver: "local", Scope: "local", Mountpoint: "/local/data", CreatedAt: "2026-12-20"})
				case "/v1.48/containers/create":
					if r.Method != "POST" || writes != 0 || json.NewDecoder(r.Body).Decode(&config) != nil || config.HostConfig.Privileged || config.User != "1000" ||
						config.HostConfig.PortBindings["80/tcp"][0].HostIP != "127.0.0.1" || !config.HostConfig.Mounts[0].ReadOnly || !config.HostConfig.Mounts[0].VolumeOptions.NoCopy {
						t.Error("unexpected create request")
					}
					writes++
					reply.Encode(map[string]string{"Id": id})
				case "/v1.48/containers/" + id + "/start":
					if !start || writes != 1 || r.Method != "POST" {
						t.Error("unexpected start")
					}
					writes++
					w.WriteHeader(204)
				case "/v1.48/containers/" + id + "/json", "/v1.48/containers/orders/json":
					if writes == 0 {
						w.WriteHeader(404)
						return
					}
					off, on, code := false, writes == 2, 0
					x := container{ID: id, Name: "/orders", Image: target.Digest, HostConfig: config.HostConfig,
						Mounts: []mounted{{Type: "volume", Name: "data", Driver: "local", Destination: "/store", Source: "/local/data", RW: &off}}}
					x.Config.Labels, x.Config.User, x.Config.Env = config.Labels, config.User, config.Env
					x.State = state{Status: "created", StartedAt: "0001-01-01T00:00:00Z", FinishedAt: "0001-01-01T00:00:00Z",
						Running: &on, Paused: &off, Restarting: &off, Dead: &off, OOMKilled: &off, ExitCode: &code}
					if on {
						x.State.Status, x.State.StartedAt = "running", "2026-12-20T00:00:00Z"
					}
					reply.Encode(x)
				default:
					t.Error(r.URL)
					w.WriteHeader(400)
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
			stamp, err := c.PreviewLaunch(ctx, target, opt)
			if err != nil {
				t.Fatal(err)
			}
			altered := opt
			altered.Ports = []string{"0.0.0.0:8080:80"}
			if _, err = c.Launch(ctx, target, altered, stamp, false); err == nil {
				t.Fatal("accepted changed port")
			}
			for _, lookup := range []bool{false, true} {
				result, err := c.Launch(ctx, target, opt, stamp, lookup)
				if err != nil || result != id {
					t.Fatal("launch", lookup, err)
				}
			}
			lock.Lock()
			defer lock.Unlock()
			if writes != map[bool]int{false: 1, true: 2}[start] {
				t.Fatal("wrong number of writes", writes)
			}
		})
	}
}
