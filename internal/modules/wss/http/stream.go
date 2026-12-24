// Package http accepts native device WebSockets on the isolated TLS listener.
package http

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/coder/websocket"
)

type Handler struct {
	Exchange          func(context.Context, []byte, string, string, bool) (device.Response, error)
	Active            func(context.Context, string) bool
	Detach            func(context.Context, string)
	mu                sync.Mutex
	live              map[string]context.CancelFunc
	closed            bool
	wg                sync.WaitGroup
	interval, silence time.Duration
}

func New() *Handler {
	return &Handler{live: make(map[string]context.CancelFunc), interval: 10 * time.Second, silence: 30 * time.Second}
}

// net/http does not drain hijacked sockets. Stop readers and wait for their
// in-flight transactions and generation-specific cleanup before closing SQLite.
func (h *Handler) Close() error {
	h.mu.Lock()
	h.closed = true
	for _, cancel := range h.live {
		cancel()
	}
	h.mu.Unlock()
	h.wg.Wait()
	return nil
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.TLS == nil || r.TLS.Version < tls.VersionTLS13 || r.RequestURI != device.WSSPath || r.Method != http.MethodGet ||
		len(r.Header.Values("Origin")) != 0 || len(r.Header.Values("Cookie")) != 0 || len(r.Header.Values("Authorization")) != 0 ||
		len(r.Header.Values("Sec-WebSocket-Protocol")) != 1 || r.Header.Get("Sec-WebSocket-Protocol") != device.WSSProtocol {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	id := rand.Text()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	h.mu.Lock()
	if h.closed || len(h.live) >= 1024 {
		h.mu.Unlock()
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	h.wg.Add(1)
	h.live[id] = cancel
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.live, id)
		h.mu.Unlock()
		h.wg.Done()
	}()
	if !h.Active(ctx, "") {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{device.WSSProtocol}})
	if err != nil {
		return
	}
	c.SetReadLimit(device.DataLimit)
	defer c.CloseNow()
	var bound atomic.Bool
	stopped := make(chan struct{})
	go func() { defer close(stopped); defer cancel(); h.keep(ctx, c, id, &bound) }()
	defer func() {
		cancel()
		<-stopped
		if bound.Load() {
			cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), device.RequestTimeout)
			defer stop()
			h.Detach(cleanup, id)
		}
	}()
	peer := ""
	for {
		kind, packet, err := c.Read(ctx)
		if err != nil || kind != websocket.MessageBinary {
			clear(packet)
			return
		}
		call, stop := context.WithTimeout(ctx, device.RequestTimeout)
		res, err := h.Exchange(call, packet, id, peer, bound.Load())
		clear(packet)
		if err != nil {
			res = device.Reply(time.Now(), device.Request{}, device.Unavailable)
		}
		if res.Code == device.OK {
			peer = res.DeviceID
			if res.Session != "" {
				bound.Store(true)
			}
		}
		body := device.EncodeReply(res)
		err = c.Write(call, websocket.MessageBinary, body)
		clear(body)
		stop()
		// A successful probe on the same socket also has no session,
		// but carries a challenge body. Only disconnect ends the stream.
		if err != nil || res.Code == device.OK && bound.Load() && res.Session == "" && len(res.Body) == 0 {
			return
		}
	}
}

func (h *Handler) keep(ctx context.Context, c *websocket.Conn, id string, bound *atomic.Bool) {
	tick := time.NewTicker(h.interval)
	defer tick.Stop()
	start := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case at := <-tick.C:
			link := ""
			if bound.Load() {
				link = id
			} else if at.Sub(start) >= h.silence {
				return
			}
			// An unanswered ping has only the remaining silence budget. Protocol
			// control frames never enter the authenticated exchange.
			ping, stop := context.WithDeadline(ctx, at.Add(h.silence-h.interval))
			ok := h.Active(ping, link) && c.Ping(ping) == nil
			stop()
			if !ok {
				return
			}
		}
	}
}
