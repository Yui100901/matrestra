package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

func TestImageHistoryFieldsAndIdentity(t *testing.T) {
	id := domain.Sum([]byte("test"))
	var stale atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("history write")
		}
		switch r.URL.Path {
		case "/v1.48/info":
			w.Write([]byte(`{"ID":"engine","OSType":"linux","Architecture":"x86_64"}`))
		case "/v1.48/images/" + id + "/history":
			fmt.Fprintf(w, `[{"Id":%q,"Created":1700000000,"Size":0,"CreatedBy":"private content","Comment":"private comment"},
    {"Id":"<missing>","Created":-5,"Size":-1},{"Id":"private unexpected","Size":65536}]`, id)
		case "/v1.48/images/" + id + "/json":
			v := id
			if stale.Load() {
				v = domain.Sum(nil)
			}
			fmt.Fprintf(w, `{"Id":%q}`, v)
		default:
			t.Error("untrusted path", r.URL)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c, err := Open(t.Context(), "/run/docker.sock", func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}, Identity{"engine", "linux/amd64"}, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err = c.ImageHistory(t.Context(), "app:latest"); err == nil {
		t.Fatal("mutable tag")
	}
	items, err := c.ImageHistory(t.Context(), id)
	if err != nil || len(items) != 3 || items[0].ID != id || items[0].Size == nil || *items[0].Size != 0 || items[1].Created != 0 || items[1].Size != nil || items[1].ID != "" {
		t.Fatal("history", err)
	}
	raw, _ := json.Marshal(items)
	if strings.Contains(string(raw), "private") {
		t.Fatal("private fields")
	}
	stale.Store(true)
	if items, err = c.ImageHistory(t.Context(), id); err == nil || len(items) > 0 {
		t.Fatal("changed image identity")
	}
}
