// Package http exposes a closed, device-only HTTPS endpoint.
package http

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/Yui100901/matrestra/protocol/device"
)

type Exchange func(context.Context, []byte) (device.Response, error)

// Bound memory and pressure on the single writer. No request waits for
// capacity with a credential-bearing packet buffered in application memory.
type handler struct {
	exchange Exchange
	slots    chan struct{}
}

func New(exchange Exchange) http.Handler {
	return handler{exchange: exchange, slots: make(chan struct{}, 128)}
}

func (h handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A request owns its stream only through the committed reply. There is
	// no persistent transport path around subsequent generation checks.
	w.Header().Set("Connection", "close")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.TLS == nil || r.TLS.Version < tls.VersionTLS13 || r.RequestURI != device.HTTPSPath {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if r.Header.Get("Content-Type") != device.ContentType || len(r.Header.Values("Content-Type")) != 1 ||
		len(r.Header.Values("Content-Encoding")) != 0 || len(r.Header.Values("Authorization")) != 0 ||
		len(r.Header.Values("Cookie")) != 0 || len(r.Header.Values("Origin")) != 0 {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		respond(w, device.Reply(time.Now(), device.Request{}, device.Unavailable))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), device.RequestTimeout)
	defer cancel()
	b, err := io.ReadAll(io.LimitReader(r.Body, device.DataLimit+1))
	defer clear(b)
	var reply device.Response
	switch {
	case len(b) > device.DataLimit:
		reply = device.Reply(time.Now(), device.Request{}, device.TooLarge)
	case err != nil || len(b) == 0 || len(r.Trailer) != 0:
		reply = device.Reply(time.Now(), device.Request{}, device.Invalid)
	default:
		reply, err = h.exchange(ctx, b)
		if err != nil || !reply.Valid() {
			reply = device.Reply(time.Now(), device.Request{}, device.Unavailable)
		}
	}
	respond(w, reply)
}

func respond(w http.ResponseWriter, reply device.Response) {
	// All response types currently published on this endpoint are control
	// messages. Never commit headers until the complete response is bounded.
	data, err := json.Marshal(reply)
	if err != nil || len(data) > device.ControlLimit {
		reply = device.Reply(time.Now(), device.Request{}, device.Unavailable)
		data, _ = json.Marshal(reply)
	}
	defer clear(data)
	code := http.StatusOK
	if reply.Code == device.Unavailable {
		code = http.StatusServiceUnavailable
	}
	if reply.Code == device.TooLarge {
		code = http.StatusRequestEntityTooLarge
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = w.Write(data)
}
