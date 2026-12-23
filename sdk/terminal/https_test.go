package terminal

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/protocol/device"
)

func tlsTest(t *testing.T, h http.HandlerFunc, max uint16) (string, *x509.CertPool) {
	t.Helper()
	srv := httptest.NewUnstartedServer(h)
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.TLS = &tls.Config{MaxVersion: max}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	return srv.URL, roots
}

func TestDedicatedDeviceHTTPS(t *testing.T) {
	for _, url := range []string{"", "http://localhost", "https://user:private@localhost", "https://host/api", "https://host/?", "https://host/#", "https://host:", "https://host/%2f"} {
		if _, err := NewHTTPS(url, nil); !errors.Is(err, device.ErrInvalid) {
			t.Fatal("unexpected origin accepted")
		}
	}
	var requests atomic.Int64
	packet := []byte("test-packet")
	url, roots := tlsTest(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		b, err := io.ReadAll(r.Body)
		if err != nil || r.TLS.Version != tls.VersionTLS13 || r.Method != "POST" || r.URL.RequestURI() != device.HTTPSPath ||
			r.Header.Get("Content-Type") != device.ContentType || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" ||
			r.Header.Get("Accept-Encoding") != "" || !bytes.Equal(b, packet) {
			t.Error("device request envelope")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(503)
		_ = json.NewEncoder(w).Encode(device.Reply(time.Now(), device.Request{}, device.Unavailable))
	}, tls.VersionTLS13)
	unknown, _ := NewHTTPS(url, x509.NewCertPool())
	if _, err := unknown(t.Context(), packet); !errors.Is(err, device.ErrInvalid) || requests.Load() != 0 {
		t.Fatal("untrusted endpoint", err)
	}
	send, err := NewHTTPS(url+"/", roots)
	if err != nil {
		t.Fatal(err)
	}
	out, err := send(t.Context(), packet)
	if err != nil || out.Code != device.Unavailable || requests.Load() != 1 {
		t.Fatal("response or implicit retry", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = send(ctx, packet); !errors.Is(err, context.Canceled) {
		t.Fatal("context", err)
	}
	url, roots = tlsTest(t, func(http.ResponseWriter, *http.Request) { t.Error("TLS downgrade") }, tls.VersionTLS12)
	send, _ = NewHTTPS(url, roots)
	if _, err := send(t.Context(), packet); !errors.Is(err, device.ErrInvalid) {
		t.Fatal("legacy TLS must not enable offline use", err)
	}
}

func TestRejectTransportAmbiguity(t *testing.T) {
	for _, mode := range []string{"redirect", "over", "exact", "denial", "encoding", "unknown", "type", "status", "duplicate"} {
		t.Run(mode, func(t *testing.T) {
			var count atomic.Int64
			url, roots := tlsTest(t, func(w http.ResponseWriter, r *http.Request) {
				if count.Add(1) > 1 {
					t.Error("followed redirect or retried")
					return
				}
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				reply := device.Reply(time.Now(), device.Request{}, device.Denied)
				switch mode {
				case "redirect":
					http.Redirect(w, r, "/login", 307)
					return
				case "type":
					w.Header().Set("Content-Type", "text/html")
				case "encoding":
					w.Header().Set("Content-Encoding", "gzip")
				case "status":
					w.WriteHeader(503)
				case "denial":
					reply.Session = rand.Text()
				case "unknown":
					reply.Code = device.Code("unsafe-echo")
				case "duplicate":
					w.Header().Add("Content-Type", "application/json")
				}
				data, _ := json.Marshal(reply)
				if mode == "over" || mode == "exact" {
					n := device.ControlLimit
					if mode == "over" {
						n++
					}
					data = append(data, bytes.Repeat([]byte{' '}, n-len(data))...)
				}
				_, _ = w.Write(data)
			}, tls.VersionTLS13)
			send, err := NewHTTPS(url, roots)
			if err != nil {
				t.Fatal(err)
			}
			reply, err := send(t.Context(), []byte("wire"))
			if mode == "exact" {
				if err != nil || reply.Code != device.Denied {
					t.Fatal("exact limit", err)
				}
			} else if !errors.Is(err, device.ErrInvalid) {
				t.Fatal("unchecked response", err)
			}
		})
	}
}

func TestBoundedClientCall(t *testing.T) {
	now := time.Now()
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	send := func(ctx context.Context, _ []byte) (device.Response, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 10*time.Second || ctx.Value(responseLimit{}) != device.ControlLimit {
			t.Error("unbounded control request")
		}
		r := device.Reply(now, device.Request{ID: rand.Text()}, device.Denied)
		return r, nil
	}
	c, err := New(Identity{ID: rand.Text(), KeyVersion: 1, Capability: 1}, key, send, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Connect(t.Context()); !errors.Is(err, device.ErrInvalid) {
		t.Fatal("uncorrelated denial", err)
	}
}
