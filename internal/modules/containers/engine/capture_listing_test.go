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
)

func TestCaptureWaitsOnlyForStoppedSource(t *testing.T) {
	id := strings.Repeat("c", 64)
	for _, tc := range []struct {
		name   string
		states []string
		fail   bool
	}{
		{"already listed", []string{"exited"}, false},
		{"delayed listing", []string{"running", "exited"}, false},
		{"restarted", []string{"restarting"}, true},
		{"absent", []string{""}, true},
		{"failed read", []string{"error"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				idx := int(calls.Add(1)) - 1
				if r.Method != "GET" || r.URL.RequestURI() != "/v1.48/containers/json?all=1" || idx >= len(tc.states) {
					t.Error("unexpected request", r.Method, r.URL, idx)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				state := tc.states[idx]
				if state == "error" {
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				if state == "" {
					w.Write([]byte("[]"))
					return
				}
				_ = json.NewEncoder(w).Encode([]map[string]string{{"Id": id, "State": state}})
			}))
			defer stub.Close()
			c := newClient("/run/docker.sock", func(ctx context.Context, _, _ string) (net.Conn, error) {
				return new(net.Dialer).DialContext(ctx, "tcp", stub.Listener.Addr().String())
			}, Identity{"engine", "linux/amd64"}, func(context.Context) error { return nil })
			defer c.Close()
			err := c.waitStoppedListing(t.Context(), id)
			if (tc.fail && !errors.Is(err, ErrUnsafe)) || (!tc.fail && err != nil) || int(calls.Load()) != len(tc.states) {
				t.Fatalf("unexpected result: %v, reads: %d", err, calls.Load())
			}
		})
	}
}
