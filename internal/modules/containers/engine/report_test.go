package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

func TestDockerSafeConfigAndReport(t *testing.T) {
	var x container
	if err := json.Unmarshal([]byte(`{"HostConfig":{"RestartPolicy":{"Name":"on-failure","MaximumRetryCount":5}}}`), &x); err != nil {
		t.Fatal(err)
	}
	x.Config.Env = []string{"MODE=never-project-this-value"}
	x.Config.Cmd = []string{"never-project-this-value"}
	x.Config.Labels = map[string]string{"com.docker.compose.project": "orders", "token": "never-project-this-value"}
	x.HostConfig.PortBindings = map[string][]portBinding{"80/tcp": {{"127.0.0.1", "8080"}}}
	if x.metadata().RestartMaxRetry != 5 {
		t.Fatal("restart retry count missing")
	}
	x.HostConfig.RestartPolicy.Name = "unless-stopped"
	if x.metadata().RestartMaxRetry != 0 {
		t.Fatal("unexpected retry count for unrelated restart policy")
	}
	visible, _ := json.Marshal(x.metadata())
	if bytes.Contains(visible, []byte("never-project-this-value")) || !bytes.Contains(visible, []byte("orders")) || !bytes.Contains(visible, []byte("MODE")) || !bytes.Contains(visible, []byte("8080:80/tcp")) {
		t.Fatal("unsafe or incomplete projection")
	}
	image := domain.Sum(nil)
	var attached, removed atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply := json.NewEncoder(w)
		switch r.URL.RequestURI() {
		case "/v1.48/info":
			w.Write([]byte(`{"ID":"engine","OSType":"linux","Architecture":"amd64"}`))
		case "/v1.48/version":
			w.Write([]byte(`{"Version":"28.0.0"}`))
		case "/v1.48/networks":
			w.Write([]byte(`[{"Name":"bridge","Driver":"bridge","IPAM":{"Config":[{"Subnet":"192.168.1.0/24"}]}}]`))
		case "/v1.48/system/df?type=image&type=volume":
			w.Write([]byte(`{"Images":[{"Id":"` + image + `","Size":1024,"SharedSize":100}],"Volumes":[{"Name":"data","UsageData":{"Size":301}}]}`))
		case "/v1.48/volumes":
			w.Write([]byte(`{"Volumes":[
				{"Name":"data","Driver":"local","Scope":"local","Mountpoint":"/local/data","CreatedAt":"t"},
				{"Name":"owned","Driver":"local","Scope":"local","Mountpoint":"/local/owned","CreatedAt":"t","Labels":{"owner":"app"}}
			]}`))
		case "/v1.48/images/json":
			w.Write([]byte("[]"))
		case "/v1.48/containers/json?all=1":
			if attached.Load() {
				reply.Encode([]map[string]string{{"Id": strings.Repeat("a", 64), "State": "exited"}})
			} else {
				w.Write([]byte("[]"))
			}
		case "/v1.48/containers/" + strings.Repeat("a", 64) + "/json":
			w.Write([]byte(`{"Id":"` + strings.Repeat("a", 64) + `","Image":"` + image + `","State":{"Status":"exited"},"Mounts":[{"Name":"data","Type":"volume","RW":false}]}`))
		case "/v1.48/volumes/data?force=false":
			if r.Method != "DELETE" || attached.Load() {
				t.Error("unsafe volume deletion")
			}
			removed.Store(true)
			w.WriteHeader(204)
		case "/v1.48/volumes/data":
			if !removed.Load() {
				t.Error("unexpected verification")
			}
			w.WriteHeader(404)
		default:
			t.Error(r.URL)
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	c, err := Open(t.Context(), "/run/docker.sock", func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}, Identity{"engine", "linux/amd64"}, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	r := c.Report(t.Context())
	if r.Version != "28.0.0" || len(r.Networks) != 1 || len(r.Images) != 1 || r.Images[0].Shared != 100 || len(r.Volumes) != 1 || r.Volumes[0].Bytes != 301 {
		t.Fatal("report", r)
	}
	stamp, err := c.PlanVolume(t.Context(), "data")
	if err != nil {
		t.Fatal(err)
	}
	if r.Images[0].References != -1 || r.Volumes[0].References != -1 {
		t.Fatal("omitted references treated as unused")
	}
	list, err := c.Inventory(t.Context())
	if err != nil || len(list.Volumes) != 2 || list.Volumes[0].Identity != stamp ||
		!list.Volumes[1].Managed || list.Volumes[1].Identity != "" {
		t.Fatal("volume eligibility", err)
	}
	attached.Store(true)
	if c.RemoveVolume(t.Context(), "data", stamp) == nil || removed.Load() {
		t.Fatal("attached volume deleted")
	}
	attached.Store(false)
	if c.RemoveVolume(t.Context(), "data", stamp) != nil || !removed.Load() {
		t.Fatal("volume not removed")
	}
}
