package control

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type exchange func(*http.Request) (*http.Response, error)

func (fn exchange) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

const callback = "http://127.0.0.1:7357/callback"

func TestConfiguration(t *testing.T) {
	c := Config{Origin: "https://control.test", AppID: "app", GrantID: "grant"}
	for _, raw := range []string{"https://e.test/../a", "https://e.test/x?code=x", "http://e.test/cb", "file:///etc/passwd", "a:/b", "http://127.0.0.1/callback"} {
		if _, err := c.Begin(raw); !errors.Is(err, ErrConfig) {
			t.Fatalf("allowed %s", raw)
		}
	}
	for _, raw := range []string{"http://control.test", "http://localhost:8080", "https://admin@control.test", "https://e.test/path", "https://e.test/#", "https://e.test?", "http://127.0.0.1.test:80"} {
		c.Origin = raw
		if _, err := c.Begin(callback); !errors.Is(err, ErrConfig) {
			t.Fatalf("allowed %s", raw)
		}
	}
}

func TestRejectUnrelatedCallback(t *testing.T) {
	c := Config{Origin: "https://control.test", AppID: "app", GrantID: "grant", Transport: exchange(func(*http.Request) (*http.Response, error) {
		t.Fatal("no network request expected")
		return nil, nil
	})}
	l, err := c.Begin(callback)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(l.URL())
	if err != nil {
		t.Fatal(err)
	}
	state := u.Query().Get("state")
	if state == "" || strings.Contains(l.URL(), l.verifier) || strings.Contains(fmt.Sprintf("%#v %v", l, l), l.verifier) {
		t.Fatal("proof leaked")
	}
	q := "?code=x&state=" + state
	for _, raw := range []string{callback + "2" + q, callback + q + "!", callback + q + "#x", callback + q + "&code=second", callback + q + "&state=" + state, callback + q + "&extra=1", callback + "?code=x", callback + "?state=" + state + "&other=x"} {
		if _, err := l.Complete(t.Context(), raw); !errors.Is(err, ErrCallback) {
			t.Fatal("unrelated callback accepted")
		}
	}
	if _, err := l.Complete(t.Context(), callback+"?state="+state+"&error=access_denied"); !errors.Is(err, ErrDenied) {
		t.Fatal("rejection ignored")
	}
	if l.URL() != "" {
		t.Fatal("attempt still active")
	}
	if _, err := l.Complete(t.Context(), callback+q); !errors.Is(err, ErrCallback) {
		t.Fatal("used callback")
	}
}

func TestRefuseRedirectAndWrongScope(t *testing.T) {
	for _, status := range []int{307, 400, 200} {
		n := 0
		c := Config{Origin: "https://control.test", AppID: "app", GrantID: "grant", Transport: exchange(func(r *http.Request) (*http.Response, error) {
			n++
			if r.URL.Host != "control.test" || r.URL.Path != "/open/v1/oauth/token" || r.Method != "POST" {
				t.Fatal("credential forwarded")
			}
			return &http.Response{Request: r, StatusCode: status, Header: http.Header{"Location": {"https://elsewhere.test/collect"}, "Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"token_type":"Bearer","access_token":"private","scope":"other","expires_in":500}`))}, nil
		})}
		if _, err := c.Machine(context.Background(), "private"); !errors.Is(err, ErrDenied) || n != 1 {
			t.Fatal("incorrect exchange", status, n, err)
		}
	}
	s := &Session{token: "private"}
	if strings.Contains(fmt.Sprintf("%#v %v", s, s), s.token) {
		t.Fatal("token leaked")
	}
}
