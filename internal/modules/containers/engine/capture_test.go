package engine

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEveryPossibleWriterMustBeKnown(t *testing.T) {
	idle := state{Status: "exited", Running: new(false), Paused: new(false), Restarting: new(false), Dead: new(false), OOMKilled: new(false), ExitCode: new(0),
		StartedAt: "2026-01-01T00:00:00Z", FinishedAt: "2026-01-01T00:00:01Z"}
	vol := volume{Name: "app", Mountpoint: "/var/lib/volumes/app/_data"}
	mount := mounted{Type: "volume", Name: vol.Name, RW: new(true), Source: vol.Mountpoint}
	check := func(s state, m mounted, want bool) {
		t.Helper()
		v := inventory{all: []container{{ID: "main", Mounts: []mounted{mount}}, {ID: "other", State: s, Mounts: []mounted{m}}}}
		if v.exclusive(vol, "main") != want {
			t.Errorf("state %s access %v", s.Status, m.RW)
		}
	}
	check(idle, mount, true)
	before := inventory{all: []container{{ID: "source", State: idle}}}
	if !stableExits(before, before)["source"] {
		t.Fatal("late notification")
	}
	other := idle
	other.FinishedAt = "2026-01-01T00:00:02Z"
	if stableExits(before, inventory{all: []container{{ID: "source", State: other}}})["source"] {
		t.Fatal("different exit")
	}
	running := idle
	running.Running = new(true)
	running.Status = "running"
	check(running, mount, false)
	check(running, mounted{Type: "bind", Source: "/var/lib/volumes", RW: new(true)}, false)
	check(running, mounted{Type: "volume", Name: vol.Name, RW: new(false)}, true)
	check(idle, mounted{Type: "volume", Name: vol.Name}, false)
	for _, status := range []string{"unknown", "paused", "removing", "dead", "restarting", "", "running"} {
		uncertain := idle
		uncertain.Status = status
		check(uncertain, mount, false)
	}
	idle.ExitCode = nil
	check(idle, mount, false)
}

func TestActivityBetweenSnapshots(t *testing.T) {
	for _, events := range []string{
		`{"Type":"container","Action":"die","Actor":{"ID":"different"}}`,
		`{"Type":"container","Action":"start","Actor":{"ID":"source"}}`,
		`{"Type":"container","Action":"start"}{"Type":"container","Action":"die"}`,
		`{"Type":"volume","Action":"destroy"}`,
		strings.Repeat(`{"Type":"volume","Action":"mount"}`, 256), `{}`, `{`,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1.48/info" {
				fmt.Fprint(w, `{"ID":"host","SystemTime":"2026-01-01T00:01:00Z"}`)
				return
			}
			io.WriteString(w, events)
		}))
		client := &Client{host: Identity{ID: "host"}, http: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			r.URL.Host = server.Listener.Addr().String()
			return http.DefaultTransport.RoundTrip(r)
		})}}
		if client.quiet(context.Background(), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), map[string]bool{"source": true}) == nil {
			t.Fatal("missing or unsafe activity")
		}
		server.Close()
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCLIVolumeNoCopy(t *testing.T) {
	for in, want := range map[string]bool{"": true, "{}": true, "null": true, `{"Name":"local"}`: true,
		`{"Name":"other"}`: false, `{"Name":"local","Options":{"type":"nfs"}}`: false, `{"unknown":1}`: false} {
		v := &volumeOptions{NoCopy: true, DriverConfig: []byte(in)}
		if v.local() != want {
			t.Fatal(in)
		}
		v.Subpath = "partial"
		if v.local() {
			t.Fatal("subpath")
		}
	}
}
