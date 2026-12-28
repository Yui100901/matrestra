package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

func TestLocalImageMutation(t *testing.T) {
	ctx := t.Context()
	id := domain.Sum([]byte("app"))
	const tag = "registry.test:5000/project/orders:v2"
	var tagged, removed, used, multiple, drift, ignore atomic.Bool
	var writes atomic.Int32
	var healthy, volume atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			writes.Add(1)
		}
		switch r.URL.Path {
		case "/v1.48/info":
			w.Write([]byte(`{"ID":"engine","OSType":"linux","Architecture":"x86_64"}`))
		case "/v1.48/images/" + id + "/json", "/v1.48/images/" + tag + "/json":
			if removed.Load() || r.URL.Path == "/v1.48/images/"+tag+"/json" && !tagged.Load() {
				w.WriteHeader(404)
				return
			}
			info := ImageInfo{ID: id, OS: "linux", Architecture: "amd64"}
			if healthy.Load() {
				info.Config.Entrypoint = []string{"/app"}
				info.Config.Healthcheck = &domain.Healthcheck{Test: []string{"CMD", "/health"}}
			}
			if volume.Load() {
				info.Config.Volumes = map[string]struct{}{"/data": {}}
			}
			if tagged.Load() {
				info.RepoTags = []string{tag}
			}
			if multiple.Load() {
				info.RepoTags = append(info.RepoTags, "other:v2")
			}
			if drift.Load() {
				info.RepoDigests = []string{"other@" + domain.Sum(nil)}
			}
			json.NewEncoder(w).Encode(info)
		case "/v1.48/containers/orders/json":
			w.WriteHeader(404)
		case "/v1.48/images/" + tag:
			if r.Method != "DELETE" || r.URL.Query().Get("force") != "false" || r.URL.Query().Get("noprune") != "true" || !multiple.Load() {
				t.Error("unsafe untag")
			}
			tagged.Store(false)
			json.NewEncoder(w).Encode([]map[string]string{{"Untagged": tag}})
		case "/v1.48/containers/json":
			if r.URL.Query().Get("all") != "1" {
				t.Error("must include stopped containers")
			}
			if used.Load() {
				json.NewEncoder(w).Encode([]map[string]string{{"ImageID": id, "State": "exited"}})
			} else {
				w.Write([]byte("[]"))
			}
		case "/v1.48/images/" + id + "/tag":
			if r.Method != "POST" || r.URL.Query().Get("repo") != "registry.test:5000/project/orders" || r.URL.Query().Get("tag") != "v2" {
				t.Error("wrong tag request")
			}
			tagged.Store(true)
			w.WriteHeader(201)
		case "/v1.48/images/" + id:
			if r.Method != "DELETE" || r.URL.Query().Get("force") != "false" || r.URL.Query().Get("noprune") != "true" {
				t.Error("unsafe delete")
			}
			if !ignore.Load() {
				removed.Store(true)
			}
			json.NewEncoder(w).Encode([]map[string]string{{"Deleted": id}})
		default:
			t.Error(r.URL)
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	c, err := Open(ctx, "/run/docker.sock", func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}, Identity{"engine", "linux/amd64"}, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, v := range []string{"../name:v1", "repo", "repo:", "repo:tag?x", "repo:tag#abc", "repo:your tag", "host:65536/r:y", "/repo:v2", "repo:me/other", "foo@" + id, id} {
		if ValidImageTag(v) {
			t.Fatal("unsafe tag", v)
		}
	}
	target := Target{Operation: strings.Repeat("B", 26), Name: "orders", Digest: id}
	if _, err = c.PreviewDeploy(ctx, target); !errors.Is(err, ErrUnsafe) {
		t.Fatal("missing health check", err)
	}
	healthy.Store(true)
	volume.Store(true)
	if _, err = c.PreviewDeploy(ctx, target); !errors.Is(err, ErrUnsafe) {
		t.Fatal("volume accepted", err)
	}
	volume.Store(false)
	if preview, err := c.PreviewDeploy(ctx, target); err != nil || preview.Image != id || preview.Configuration == "" || writes.Load() != 0 {
		t.Fatal("unverified deploy preview", err)
	} else {
		target.RuntimeUser = "1000:1000"
		custom, err := c.PreviewDeploy(ctx, target)
		if err != nil || custom.Configuration == preview.Configuration || writes.Load() != 0 {
			t.Fatal("runtime user not included in preview", err)
		}
	}
	p, err := c.PlanImage(ctx, id, "tag", tag)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.ChangeImage(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err = c.ChangeImage(ctx, p); !errors.Is(err, ErrImageChanged) {
		t.Fatal("unexpected overwrite", err)
	}
	if _, err = c.PlanImage(ctx, id, "untag", tag); err == nil {
		t.Fatal("allowed removal of last tag")
	}
	multiple.Store(true)
	untag, err := c.PlanImage(ctx, id, "untag", tag)
	if err != nil || untag.Previous != "other:v2" {
		t.Fatal("retained tag", err)
	}
	normal := c.guard
	c.guard = func(context.Context) error { multiple.Store(false); return nil }
	if err = c.ChangeImage(ctx, untag); !errors.Is(err, ErrImageChanged) || writes.Load() != 1 {
		t.Fatal("tag changed while checking lease", err)
	}
	c.guard = normal
	multiple.Store(true)
	if err = c.ChangeImage(ctx, untag); err != nil || tagged.Load() || removed.Load() {
		t.Fatal("untag", err)
	}
	multiple.Store(false)
	tagged.Store(true)
	p, err = c.PlanImage(ctx, id, "remove", "")
	if err != nil || p.Previous != tag {
		t.Fatal("missing old tag", err)
	}
	for _, flag := range []*atomic.Bool{&used, &multiple, &drift} {
		flag.Store(true)
		if err = c.ChangeImage(ctx, p); !errors.Is(err, ErrImageChanged) {
			t.Fatal("accepted stale delete", err)
		}
		flag.Store(false)
	}
	if writes.Load() != 2 {
		t.Fatal("mutation on stale plan", writes.Load())
	}
	ignore.Store(true)
	if err = c.ChangeImage(ctx, p); !errors.Is(err, ErrReply) {
		t.Fatal("missing postcheck", err)
	}
	ignore.Store(false)
	if err = c.ChangeImage(ctx, p); err != nil || !removed.Load() {
		t.Fatal("delete", err)
	}
}
