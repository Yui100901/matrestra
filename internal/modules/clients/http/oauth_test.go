package clientshttp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSecureTransportAndStrictForms(t *testing.T) {
	h := secure(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, test := range []struct {
		scheme, peer, origin string
		want                 int
	}{
		{"http", "192.0.2.1:1234", "", 403}, {"https", "192.0.2.1:1234", "https://other.example", 403},
		{"http", "127.0.0.1:8080", "", 204}, {"https", "192.0.2.1:1234", "", 204},
	} {
		r := httptest.NewRequest("POST", test.scheme+"://auth.example/open/v1/oauth/token", nil)
		r.RemoteAddr = test.peer
		r.Header.Set("X-Forwarded-Proto", "https")
		r.Header.Set("X-Forwarded-For", "127.0.0.1")
		if test.origin != "" {
			r.Header.Set("Origin", test.origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != test.want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(test, w.Code)
		}
	}
	for _, body := range []string{"grant_type=a&grant_type=b", "grant_type=a&scope=%", "grant_type=" + strings.Repeat("a", 8192), "", "grant_type=a&secret=s"} {
		r := httptest.NewRequest("POST", "/open/v1/oauth/token", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if q, err := form(r); err == nil && exact(q, "grant_type") {
			t.Fatal("malformed input accepted")
		}
	}
}
