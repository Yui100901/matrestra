package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

func TestTransferTagRechecksStoppedUsersAndExactDestination(t *testing.T) {
	ctx := t.Context()
	const tag = "registry.test:5000/project/app:candidate"
	pin := domain.Pin{ID: domain.Sum([]byte("config")), Manifest: domain.Sum([]byte("manifest")), Platform: "linux/amd64"}
	old := domain.Sum([]byte("old"))
	var write atomic.Int32
	var used, drift, applied, unknown atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.48/info":
			w.Write([]byte(`{"ID":"engine","OSType":"linux","Architecture":"x86_64"}`))
		case "/v1.48/images/" + pin.ID + "/json":
			json.NewEncoder(w).Encode(ImageInfo{ID: pin.ID, OS: "linux", Architecture: "amd64"})
		case "/v1.48/images/" + tag + "/json":
			id := old
			if drift.Load() {
				id = domain.Sum([]byte("changed"))
			}
			if applied.Load() {
				id = pin.ID
			}
			json.NewEncoder(w).Encode(ImageInfo{ID: id, OS: "linux", Architecture: "amd64", RepoTags: []string{tag}})
		case "/v1.48/containers/json":
			if r.URL.Query().Get("all") != "1" {
				t.Error("omitted stopped containers")
			}
			switch {
			case unknown.Load():
				w.Write([]byte("null"))
			case used.Load():
				json.NewEncoder(w).Encode([]map[string]string{{"ImageID": old, "State": "exited"}})
			default:
				w.Write([]byte("[]"))
			}
		case "/v1.48/images/" + pin.ID + "/tag":
			if r.Method != "POST" || r.URL.Query().Has("force") || r.URL.Query().Get("repo") != "registry.test:5000/project/app" || r.URL.Query().Get("tag") != "candidate" {
				t.Error("unsafe tag")
			}
			write.Add(1)
			applied.Store(true)
			w.WriteHeader(201)
		default:
			t.Error("unexpected Docker request", r.URL)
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
	if got, err := c.TransferTag(ctx, tag, pin); err != nil || got != old {
		t.Fatal("previous tag", err)
	}
	for _, v := range []*atomic.Bool{&unknown, &used, &drift} {
		v.Store(true)
		if err := c.MoveTransferTag(ctx, tag, old, pin); !errors.Is(err, ErrImageChanged) || write.Load() != 0 {
			t.Fatal("tag changed despite guard", err)
		}
		v.Store(false)
	}
	if err := c.MoveTransferTag(ctx, tag, old, pin); err != nil || write.Load() != 1 {
		t.Fatal("move", err)
	}
	if got, err := c.TransferTag(ctx, tag, pin); err != nil || got != pin.ID {
		t.Fatal("unverified effect", err)
	}
}
