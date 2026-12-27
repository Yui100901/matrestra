package engine

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func frame(stream byte, text string) string {
	h := []byte{stream, 0, 0, 0, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(h[4:], uint32(len(text)))
	return string(h) + text
}

const logStamp = "2026-01-02T03:04:05.123456789Z"

func TestLogFrames(t *testing.T) {
	start := logStamp + " "
	raw := frame(1, start+"中"[:1]) + frame(2, start+"line2\n") + frame(1, "中"[1:]+"\n"+start+"line3")
	page, err := logPage(strings.NewReader(raw), false, LogPosition{})
	if err != nil || len(page.Lines) != 3 || page.Lines[0].Text != "中" || page.Lines[1].Text != "line2" || page.Lines[2].Text != "line3" ||
		page.Next.Stamp != logStamp || page.Next.Count != 3 || page.Gap || page.More {
		t.Fatal("interleaved partial frames", err, page)
	}
	repeat, err := logPage(strings.NewReader(raw), false, page.Next)
	if err != nil || len(repeat.Lines) != 0 || repeat.Next != page.Next || repeat.Gap {
		t.Fatal("duplicate inclusive position", err)
	}
	raw = strings.Repeat(start+"ok\r\n", 132)
	page, err = logPage(strings.NewReader(raw), true, page.Next)
	if err != nil || len(page.Lines) != 128 || !page.More || page.Next.Count != 131 || page.Lines[0].Text != "ok" {
		t.Fatal("pagination", err)
	}
	last, err := logPage(strings.NewReader(raw), true, page.Next)
	if err != nil || len(last.Lines) != 1 || last.More || last.Next.Count != 132 {
		t.Fatal("lost lookahead", err)
	}
	gap, err := logPage(strings.NewReader("2026-01-02T03:04:08Z next\n"), true, last.Next)
	if err != nil || !gap.Gap || len(gap.Lines) != 1 {
		t.Fatal("missed rotation", err)
	}
	rounded := "2026-01-02T03:04:05.123Z older\n" + start + "seen\n"
	p, err := logPage(strings.NewReader(rounded), true, LogPosition{Stamp: logStamp, Count: 1})
	if err != nil || p.Gap || len(p.Lines) != 0 || p.Next.Count != 1 || p.Next.Stamp != logStamp {
		t.Fatal("rounded boundary replayed earlier records", err)
	}
	for _, bad := range []string{"incomplete", frame(3, start+"no\n"), frame(1, "bad timestamp\n"), frame(2, "half")[:9],
		"\x01\x00\x00\x00\x7f\xff\xff\xff", frame(1, start+strings.Repeat("x", logBudget))} {
		if b, err := logPage(strings.NewReader(bad), false, LogPosition{}); err == nil || len(b.Lines) > 0 {
			t.Fatal("accepted malformed stream")
		}
	}
	masked, err := logPage(strings.NewReader(start+strings.Repeat("x", 2049)+"\n"+start+"\xff\n"), true, LogPosition{})
	if err != nil || len(masked.Lines) != 2 || masked.Lines[0].Text != "[已脱敏]" || masked.Lines[1].Text != "[已脱敏]" {
		t.Fatal("partial or malformed line exposed", err)
	}
}

func TestLogIdentityAndGrant(t *testing.T) {
	id := strings.Repeat("a", 64)
	const host = "pinned-docker"
	var changed, denied atomic.Bool
	var read atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected write")
		}
		switch r.URL.Path {
		case "/v1.48/info":
			fmt.Fprintf(w, `{"ID":%q,"OSType":"linux","Architecture":"amd64"}`, host)
		case "/v1.48/containers/" + id + "/json":
			got := id
			if changed.Load() {
				got = strings.Repeat("b", 64)
			}
			fmt.Fprintf(w, `{"Id":%q,"Config":{"Tty":false},"HostConfig":{"LogConfig":{"Type":"json-file"}}}`, got)
		case "/v1.48/containers/" + id + "/logs":
			if r.URL.RawQuery != "stdout=1&stderr=1&timestamps=1&tail=64" {
				t.Error(r.URL.RawQuery)
			}
			n := read.Add(1)
			if n == 1 {
				changed.Store(true)
			} else {
				denied.Store(true)
			}
			_, _ = io.WriteString(w, frame(1, logStamp+" hidden\n"))
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer server.Close()
	c, err := Open(t.Context(), "/run/test.sock", func(ctx context.Context, network, path string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}, Identity{ID: host, Platform: "linux/amd64"}, func(context.Context) error {
		if denied.Load() {
			return errors.New("removed grant")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, target := range []string{"app", id[:12], id + "/logs", id, id, id, id} {
		if p, err := c.Logs(t.Context(), target, LogPosition{}); err == nil || len(p.Lines) > 0 {
			t.Fatal("delivered a changed or unauthorized response")
		}
		if read.Load() == 1 {
			changed.Store(false)
		}
	}
	if read.Load() != 2 {
		t.Fatal("read with missing grant or invalid id", read.Load())
	}
}

func TestLogByNameFollowsRecreationOnlyBetweenReads(t *testing.T) {
	const name = "web-prod"
	first, second := strings.Repeat("a", 64), strings.Repeat("b", 64)
	var generation atomic.Int32
	var churn, collision atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := first
		if generation.Load() != 0 {
			id = second
		}
		switch r.URL.Path {
		case "/v1.48/info":
			fmt.Fprint(w, `{"ID":"pinned","OSType":"linux","Architecture":"amd64"}`)
		case "/v1.48/containers/" + name + "/json":
			actual := "/" + name
			if collision.Load() {
				actual += "2"
			}
			fmt.Fprintf(w, `{"Id":%q,"Name":%q,"Config":{"Tty":true},"HostConfig":{"LogConfig":{"Type":"json-file"}}}`, id, actual)
		case "/v1.48/containers/" + id + "/logs":
			if r.URL.Query().Get("tail") != "64" {
				t.Error("cursor crossed instances", r.URL.RawQuery)
			}
			if churn.Load() {
				generation.Store(0)
			}
			fmt.Fprintln(w, logStamp, id)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer server.Close()
	c, err := Open(t.Context(), "/run/test.sock", func(ctx context.Context, network, path string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}, Identity{ID: "pinned", Platform: "linux/amd64"}, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, selector := range []string{"name:", "name:--all", "name:app/logs", "name:bad?query", "app"} {
		if ValidLogSelector(selector) {
			t.Fatal(selector)
		}
	}
	var cursor LogPosition
	for i, want := range []string{first, second} {
		generation.Store(int32(i))
		p, err := c.Logs(t.Context(), "name:"+name, cursor)
		if err != nil || p.Next.Epoch != want || len(p.Lines) != 1 || p.Lines[0].Text != want {
			t.Fatal("wrong instance", p, err)
		}
		cursor = p.Next
	}
	collision.Store(true)
	if p, err := c.Logs(t.Context(), "name:"+name, LogPosition{}); err == nil || len(p.Lines) > 0 {
		t.Fatal("prefix accepted")
	}
	collision.Store(false)
	churn.Store(true)
	if p, err := c.Logs(t.Context(), "name:"+name, LogPosition{}); err == nil || len(p.Lines) > 0 {
		t.Fatal("unstable instance returned logs")
	}
}
