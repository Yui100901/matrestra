package http

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/coder/websocket"
)

func TestBoundedStreamAndSilentPeer(t *testing.T) {
	h := New()
	if h.interval != 10*time.Second || h.silence != 30*time.Second {
		t.Fatal("keepalive defaults")
	}
	h.interval, h.silence = 60*time.Millisecond, 500*time.Millisecond
	var business, probes atomic.Int64
	detached := make(chan string, 3)
	h.Active = func(_ context.Context, id string) bool {
		if id != "" {
			probes.Add(1)
		}
		return true
	}
	h.Detach = func(_ context.Context, id string) { detached <- id }
	h.Exchange = func(ctx context.Context, b []byte, id, peer string, bound bool) (device.Response, error) {
		business.Add(1)
		now := time.Now()
		r := device.Reply(now, device.NewRequest(now, "connect", 1, 1), device.OK)
		r.State, r.DeviceID, r.Generation, r.KeyVersion = "active", rand.Text(), 1, 1
		r.Session, r.IdleUntil = rand.Text(), now.Add(device.SessionIdle).UnixMilli()
		return r, nil
	}
	srv := httptest.NewUnstartedServer(h)
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS13}
	srv.StartTLS()
	defer srv.Close()
	defer h.Close()
	url := "wss" + strings.TrimPrefix(srv.URL, "https") + device.WSSPath
	dial := func(path string, headers http.Header) (*websocket.Conn, error) {
		c, _, err := websocket.Dial(t.Context(), path, &websocket.DialOptions{HTTPClient: srv.Client(), HTTPHeader: headers, Subprotocols: []string{device.WSSProtocol}})
		return c, err
	}
	for _, header := range []string{"Cookie", "Authorization", "Origin"} {
		if c, err := dial(url, http.Header{header: {"ambient"}}); err == nil {
			c.CloseNow()
			t.Fatal(header)
		}
	}
	if c, err := dial(url+"?device=other", nil); err == nil {
		c.CloseNow()
		t.Fatal("query accepted")
	}
	for _, wire := range []struct {
		typ  websocket.MessageType
		size int
	}{{websocket.MessageText, 10}, {websocket.MessageBinary, device.DataLimit + 1}} {
		c, err := dial(url, nil)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		_ = c.Write(ctx, wire.typ, make([]byte, wire.size))
		if _, _, err := c.Read(ctx); err == nil || ctx.Err() != nil {
			t.Fatal("malformed frame not closed", err)
		}
		cancel()
		c.CloseNow()
	}
	c, err := dial(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	// A peer which does not read will not send a pong. The fake exchange
	// marks it authenticated so the timeout covers an established socket.
	if err := c.Write(t.Context(), websocket.MessageBinary, make([]byte, device.DataLimit)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-detached:
	case <-time.After(3 * time.Second):
		t.Fatal("missing disconnect")
	}
	if probes.Load() == 0 || business.Load() != 1 {
		t.Fatal("control traffic entered the exchange", probes.Load(), business.Load())
	}
}
