package http

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/protocol/device"
)

func TestBoundedListenerRejectsBeforeExchange(t *testing.T) {
	calls := 0
	h := handler{slots: make(chan struct{}, 1), exchange: func(_ context.Context, _ []byte) (device.Response, error) {
		calls++
		return device.Response{}, errors.New("CANARY")
	}}
	check := func(body string, version uint16, want int) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, device.HTTPSPath, strings.NewReader(body))
		if version != 0 {
			r.TLS = &tls.ConnectionState{Version: version}
		}
		r.Header.Set("Content-Type", device.ContentType)
		r.Header.Set("X-Forwarded-Proto", "https")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || bytes.Contains(w.Body.Bytes(), []byte("CANARY")) {
			t.Fatal("unsafe device response", w.Code)
		}
	}
	check("CANARY", 0, 404)
	check("CANARY", tls.VersionTLS12, 404)
	check(strings.Repeat("x", device.DataLimit+1), tls.VersionTLS13, 413)
	h.slots <- struct{}{}
	check("CANARY", tls.VersionTLS13, 503)
	<-h.slots
	if calls != 0 {
		t.Fatal("exchange called before admission")
	}
	check("CANARY", tls.VersionTLS13, 503)
	if calls != 1 || len(h.slots) != 0 {
		t.Fatal("capacity not released")
	}
}
