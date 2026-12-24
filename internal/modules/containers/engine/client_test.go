package engine

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

func TestOnlyPinnedEndpoint(t *testing.T) {
	var changed, blocked atomic.Bool
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1.48/info" {
			if changed.Load() {
				w.Write([]byte(`{"ID":"different","OSType":"linux","Architecture":"amd64"}`))
				return
			}
			w.Write([]byte(`{"ID":"configured","OSType":"linux","Architecture":"amd64"}`))
			return
		}
		requests.Add(1)
		http.Error(w, "reflected test credential", http.StatusBadRequest)
	}))
	defer server.Close()
	dial := func(ctx context.Context, n, addr string) (net.Conn, error) {
		if n != "unix" || addr != "/run/test.sock" {
			t.Error("unexpected endpoint")
		}
		return new(net.Dialer).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}
	deny := errors.New("rejected")
	guard := func(context.Context) error {
		if blocked.Load() {
			return deny
		}
		return nil
	}
	host := Identity{"configured", "linux/amd64"}
	for _, s := range []string{"tcp://localhost:2375", "../other.sock", "/path/../other.sock", "/run/a.sock?other.sock"} {
		if _, err := Open(t.Context(), s, dial, host, guard); err == nil {
			t.Fatal(s)
		}
	}
	c, err := Open(t.Context(), "/run/test.sock", dial, host, guard)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err = c.InspectImage(t.Context(), "moved:latest"); err == nil {
		t.Fatal("used tag")
	}
	if _, err = c.InspectImage(t.Context(), domain.Sum(nil)); err != ErrReply || strings.Contains(err.Error(), "credential") {
		t.Fatal("unexpected engine error")
	}
	blocked.Store(true)
	if err = c.change(t.Context(), "POST", "/example", nil, nil); !errors.Is(err, deny) {
		t.Fatal(err)
	}
	blocked.Store(false)
	changed.Store(true)
	if err = c.change(t.Context(), "POST", "/example", nil, nil); err != ErrEndpoint || requests.Load() != 1 {
		t.Fatal("daemon changed")
	}
}
func TestProgressFailsClosed(t *testing.T) {
	for _, s := range []string{"", `{"error":"secret"}`, `{"stream":"ok"}{"errorDetail":{"message":"secret"}}`, `{"aux":{"ID":"latest"}}`, `{"stream":"ok"} trailing`} {
		if _, err := progress([]byte(s)); err != ErrReply {
			t.Fatal("accepted an incomplete result")
		}
	}
}
