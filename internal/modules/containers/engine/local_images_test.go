package engine

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestLocalImageMutation(t *testing.T) {
	ctx := t.Context()
	id := domain.Sum([]byte("app"))
	const tag = "registry.test:5000/project/orders:v2"
	var tagged, removed, used, multiple, drift, ignore atomic.Bool
	var writes atomic.Int32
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
	if writes.Load() != 1 {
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
