// Package wss supplies a single native WebSocket transport for terminal.Client.
// A new socket needs a fresh Client.Connect. No operation is replayed on loss.
package wss

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
	"github.com/coder/websocket"
)

type Conn struct {
	c       *websocket.Conn
	mu      sync.Mutex
	replies chan device.Response
	done    chan struct{}
	failure error
}

func Dial(ctx context.Context, origin string, roots *x509.CertPool) (*Conn, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "wss" || u.Hostname() == "" || u.User != nil || u.RawPath != "" ||
		u.Path != "" && u.Path != "/" || strings.ContainsAny(origin, "?#") || strings.HasSuffix(u.Host, ":") {
		return nil, device.ErrInvalid
	}
	u.Path = device.WSSPath
	if roots != nil {
		roots = roots.Clone()
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots}, TLSHandshakeTimeout: device.RequestTimeout, MaxResponseHeaderBytes: 16 << 10, DisableCompression: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ctx, cancel := context.WithTimeout(ctx, device.RequestTimeout)
	defer cancel()
	c, r, err := websocket.Dial(ctx, u.String(), &websocket.DialOptions{HTTPClient: client, Subprotocols: []string{device.WSSProtocol}})
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var cert *tls.CertificateVerificationError
		if r != nil || errors.As(err, &cert) {
			return nil, device.ErrInvalid
		}
		return nil, terminal.ErrTransport
	}
	if c.Subprotocol() != device.WSSProtocol {
		c.CloseNow()
		return nil, device.ErrInvalid
	}
	c.SetReadLimit(device.ControlLimit)
	w := &Conn{c: c, replies: make(chan device.Response, 1), done: make(chan struct{}), failure: terminal.ErrTransport}
	go w.read()
	return w, nil
}

// Keep a reader active between requests so RFC 6455 pings receive a pong.
// Business replies are still matched by correlation in terminal.Client.
func (w *Conn) read() {
	defer close(w.done)
	defer w.c.CloseNow()
	for {
		kind, b, err := w.c.Read(context.Background())
		if err != nil {
			if errors.Is(err, websocket.ErrMessageTooBig) {
				w.failure = device.ErrInvalid
			}
			return
		}
		var reply device.Response
		err = device.Decode(b, &reply)
		clear(b)
		if kind != websocket.MessageBinary || err != nil || !reply.Valid() {
			w.failure = device.ErrInvalid
			return
		}
		select {
		case w.replies <- reply:
		default:
			w.failure = device.ErrInvalid
			return
		}
	}
}
func (w *Conn) Close() error { _ = w.c.CloseNow(); <-w.done; return nil }

func (w *Conn) Exchange(ctx context.Context, packet []byte) (device.Response, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var zero device.Response
	if len(packet) == 0 || len(packet) > device.DataLimit {
		return zero, device.ErrInvalid
	}
	ctx, stop := context.WithTimeout(ctx, device.RequestTimeout)
	defer stop()
	if err := w.c.Write(ctx, websocket.MessageBinary, packet); err != nil {
		if ctx.Err() != nil {
			return zero, ctx.Err()
		}
		return zero, terminal.ErrTransport
	}
	select {
	case r := <-w.replies:
		return r, nil
	case <-ctx.Done():
		_ = w.Close()
		return zero, ctx.Err()
	case <-w.done:
		select {
		case r := <-w.replies:
			return r, nil
		default:
			return zero, w.failure
		}
	}
}
