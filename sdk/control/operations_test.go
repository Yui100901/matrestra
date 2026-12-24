package control

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const testID = "valid_instance_1234567"

func stub(status int, content, body string) *Session {
	return &Session{config: Config{Origin: "https://test.example.org", AppID: "app", GrantID: "grant", Transport: exchange(func(r *http.Request) (*http.Response, error) {
		return &http.Response{Request: r, StatusCode: status, Header: http.Header{"Content-Type": {content}, "Retry-After": {"60"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}, token: "private"}
}

func TestClientRefusesUntrustedPathsAndDiagnostics(t *testing.T) {
	s := stub(202, "application/json", `{"id":"a_long_random_id12345","acceptedAt":10,"statusUrl":"https://elsewhere.example/capture"}`)
	ctx := t.Context()
	for _, bad := range []string{"x", "../other", testID + "/escape", testID + "?token=y", testID + "%2f"} {
		if _, err := s.Catalog(ctx, bad); !errors.Is(err, ErrConfig) {
			t.Fatal("invalid instance accepted")
		}
		if _, err := s.Result(ctx, bad); !errors.Is(err, ErrConfig) {
			t.Fatal("invalid ID accepted")
		}
	}
	if _, err := s.Submit(ctx, testID, "dim", 1, "ok", json.RawMessage("{}")); !errors.Is(err, ErrResponse) {
		t.Fatal("foreign URL")
	}
	if _, err := s.Submit(ctx, testID, "dim", 1, "bad\nheader", json.RawMessage("{}")); !errors.Is(err, ErrConfig) {
		t.Fatal("invalid key")
	}
	s = stub(429, "application/json", `{"code":"rate_limited","requestId":"request_01234567890","detail":"private"}`)
	var e *HTTPError
	if _, err := s.Properties(ctx, testID); !errors.As(err, &e) || e.RetryAfter != time.Minute || e.RequestID == "" || strings.Contains(err.Error(), "private") {
		t.Fatal("retry hint")
	}
	s = stub(500, "application/json", `{"code":"private","requestId":"private"}`)
	if _, err := s.Result(ctx, testID); !errors.As(err, &e) || e.RequestID != "" || strings.Contains(err.Error(), "private") {
		t.Fatal("untrusted diagnostics")
	}
	s.config.Transport = exchange(func(*http.Request) (*http.Response, error) { return nil, errors.New("private") })
	if _, err := s.Result(ctx, testID); !errors.Is(err, ErrNetwork) {
		t.Fatal("untrusted network diagnostics")
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Result(ctx, testID); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation")
	}
}

func TestCursorProgressAndExplicitGaps(t *testing.T) {
	const ready = "id: first_cursor_123456\nevent: ready\ndata: {}\n\n"
	const change = "id: second_cursor_123456\nevent: change\ndata: {\"role\":\"fan\",\"index\":1,\"field\":\"event.on\",\"kind\":\"event\"}\n\n"
	const ping = "event: keepalive\ndata: {}\n\n"
	const gap = "event: resync_required\ndata: {}\n\n"
	const mime = "text/event-stream; charset=utf-8"
	s := stub(200, mime, ready+ping+change+gap)
	live, err := s.Subscribe(t.Context(), "first_cursor_123456")
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	if v, err := live.Next(); err != nil || v.Role != "fan" || live.Cursor() != "second_cursor_123456" {
		t.Fatal("change", err)
	}
	if _, err := live.Next(); !errors.Is(err, ErrResync) || live.Cursor() != "second_cursor_123456" {
		t.Fatal("cursor reset without confirmation")
	}
	for _, raw := range []string{ready + ready, ready + change + change, ready + "event: change\ndata: {}\n\n", ready + "id: x\n", ready + "data: " + strings.Repeat("x", 18000) + "\n\n"} {
		live, err := stub(200, mime, raw).Subscribe(t.Context(), "")
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(raw, ready+change) {
			if _, err := live.Next(); err != nil {
				t.Fatal(err)
			}
		}
		previous := live.Cursor()
		if _, err := live.Next(); err == nil || live.Cursor() != previous {
			t.Fatal("advanced after damaged message")
		}
		live.Close()
	}
	if _, err := s.Subscribe(t.Context(), "different_cursor_123456"); !errors.Is(err, ErrResponse) {
		t.Fatal("silent cursor replacement")
	}
	if _, err := stub(410, "application/json", `{"code":"resync_required"}`).Subscribe(t.Context(), "first_cursor_123456"); !errors.Is(err, ErrResync) {
		t.Fatal("expired cursor")
	}
}
