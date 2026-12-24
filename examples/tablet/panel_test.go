package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	wire "github.com/Yui100901/matrestra/protocol/control"
	"github.com/Yui100901/matrestra/sdk/control"
)

type roomStub struct {
	catalog wire.Catalog
	result  wire.Invocation
	failure error
	sent    []intent
}

func (s *roomStub) Catalog(context.Context, string) (wire.Catalog, error) { return s.catalog, nil }
func (s *roomStub) Submit(_ context.Context, room, op string, v int64, key string, body json.RawMessage) (wire.Accepted, error) {
	s.sent = append(s.sent, intent{op, key, v, body})
	s.result = wire.Invocation{InstanceID: room, ID: "public-invocation", Key: op, Version: v, AcceptedAt: 1, State: "running"}
	return wire.Accepted{ID: s.result.ID, AcceptedAt: s.result.AcceptedAt}, s.failure
}
func (s *roomStub) Result(context.Context, string) (wire.Invocation, error) { return s.result, nil }

func panelFor(t *testing.T) (*panel, *roomStub) {
	t.Helper()
	low, high := 1.5, 70.0
	dim := wire.Field{Key: "brightness", Required: true, Unit: "%", Type: "integer", Minimum: &low, Maximum: &high}
	api := &roomStub{catalog: wire.Catalog{InstanceID: "room", Operations: []wire.Operation{
		{Key: "meeting", Version: 1}, {Key: "meeting", Version: 2, Inputs: []wire.Field{dim}},
		{Key: "dim", Version: 2, Inputs: []wire.Field{dim}},
		{Key: "dim", Version: 3, Inputs: []wire.Field{{Key: "target"}}},
		{Key: "hot", Version: 4},
	}}}
	var p panel
	if err := p.load(t.Context(), api, "room"); err != nil || p.Dim != 2 || p.Meeting != 1 || p.Min != 2 || p.Max != 70 {
		t.Fatal("wrong operation projection", err)
	}
	return &p, api
}

func TestOnlyRenderedRoomInputs(t *testing.T) {
	p, _ := panelFor(t)
	for _, q := range []string{"action=dim", "action=dim&brightness=1", "action=dim&brightness=71", "action=dim&brightness=2.5",
		"action=dim&brightness=2&brightness=3", "action=dim&brightness=03", "action=dim&brightness=35&source=APP",
		"action=meeting&version=2", "action=meeting&target=other", "action=hot", "action=retry", "action=meeting&nonce=fake"} {
		v, _ := url.ParseQuery("nonce=" + p.Nonce + "&" + q)
		if p.form(v) != nil {
			t.Fatal("unexpected form accepted", q)
		}
	}
	if in := p.form(url.Values{"nonce": {p.Nonce}, "action": {"meeting"}}); in == nil || string(in.inputs) != "{}" || in.version != 1 {
		t.Fatal("meeting not pinned")
	}
}

func TestAmbiguousSubmitKeepsIntent(t *testing.T) {
	p, api := panelFor(t)
	form := url.Values{"nonce": {p.Nonce}, "action": {"dim"}, "brightness": {"70"}}
	in := p.form(form)
	if in == nil || in.version != 2 || string(in.inputs) != `{"brightness":70}` {
		t.Fatal("dim contract")
	}
	api.failure = control.ErrNetwork
	if p.submit(t.Context(), api, "room", in) == nil || p.form(form) != nil || !p.Retry() || !p.Locked() {
		t.Fatal("lost response must freeze new submissions")
	}
	form.Set("nonce", p.Nonce)
	if p.form(form) != nil {
		t.Fatal("new intent while ambiguous")
	}
	retry := p.form(url.Values{"nonce": {p.Nonce}, "action": {"retry"}})
	if retry != in {
		t.Fatal("intent replaced")
	}
	api.failure = nil
	if err := p.submit(t.Context(), api, "room", retry); err != nil || p.Retry() || !p.Locked() || api.sent[0].key == "" || api.sent[0].key != api.sent[1].key {
		t.Fatal("retry", err)
	}
	if err := p.refresh(t.Context(), api, "room"); err != nil || !p.poll() || !p.Locked() {
		t.Fatal("running", err)
	}
	api.result.InstanceID = "other"
	if err := p.load(t.Context(), api, "room"); err == nil || p.Ready() || p.Latest.InstanceID != "room" {
		t.Fatal("foreign result")
	}
	api.result.InstanceID = "room"
	api.result.State = "unknown"
	if err := p.load(t.Context(), api, "room"); err != nil || p.poll() || !p.Locked() || len(api.sent) != 2 {
		t.Fatal("unknown result", err)
	}
}

func TestRoomProgressStaysDistinct(t *testing.T) {
	p, api := panelFor(t)
	in := p.form(url.Values{"nonce": {p.Nonce}, "action": {"meeting"}})
	if err := p.submit(t.Context(), api, "room", in); err != nil {
		t.Fatal(err)
	}
	api.result.State = "partial"
	api.result.Targets = []wire.Target{
		{Role: "front", Index: 1, State: "succeeded", SentAt: 2, ReceivedAt: 3, Confirmation: "confirmed", ConfirmedAt: 4},
		{Role: "side", Index: 2, State: "skipped", Reason: "offline"},
	}
	if err := p.refresh(t.Context(), api, "room"); err != nil || p.Locked() {
		t.Fatal("partial", err)
	}
	var out bytes.Buffer
	if err := page.ExecuteTemplate(&out, "page.html", display{Label: "<script>untrusted</script>", Panel: p}); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"已受理", "部分成功", "主灯 1", "属性已确认", "辅灯 2", "设备离线", "public-invocation"} {
		if !strings.Contains(out.String(), w) {
			t.Fatal("missing", w)
		}
	}
	if strings.Contains(out.String(), "<script>untrusted") || strings.Contains(out.String(), in.key) {
		t.Fatal("leak")
	}
	api.failure = &control.HTTPError{Status: 409}
	in = p.form(url.Values{"nonce": {p.Nonce}, "action": {"meeting"}})
	if p.submit(t.Context(), api, "room", in) == nil || !p.Conflict || !p.Locked() || p.Retry() {
		t.Fatal("conflict")
	}
}

func TestLocalRoomBoundary(t *testing.T) {
	p, _ := panelFor(t)
	app := &tablet{host: "127.0.0.1:7357", instance: "room", cookie: "local", launch: "one", started: true, panel: *p, session: &control.Session{ExpiresAt: time.Now().Add(time.Minute)}}
	for _, c := range []struct {
		origin, path, body string
		status             int
	}{
		{"http://attacker.invalid", "invoke", "", 403},
		{"http://127.0.0.1:7357", "invoke?instance=other", "", 403},
		{"http://127.0.0.1:7357", "invoke", strings.Repeat("x", 1025), 400},
		{"http://127.0.0.1:7357", "invoke", "nonce=stale&action=meeting", 409},
	} {
		req := httptest.NewRequest(http.MethodPost, "http://"+app.host+"/tablet/"+c.path, strings.NewReader(c.body))
		req.AddCookie(&http.Cookie{Name: "local", Value: "one"})
		req.Header.Set("Origin", c.origin)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		if w.Code != c.status {
			t.Fatal(c.path, w.Code)
		}
	}
	app.failed(&control.HTTPError{Status: 401})
	if app.session != nil || app.panel.Nonce != "" || app.panel.Ready() {
		t.Fatal("retained expired session")
	}
}

func TestDimDefaultOnlyUsesFreshAllowedValues(t *testing.T) {
	p, _ := panelFor(t)
	for _, tc := range []struct {
		sample string
		stale  bool
		want   int
	}{
		{"62", false, 62}, {"30", true, 50}, {"81", false, 50}, {"35.5", false, 50}, {"null", false, 50},
	} {
		view := *p
		view.readings(wire.Properties{Properties: []wire.Property{{
			Role: "front", Field: "property.brightness", Index: 1, Quality: "good", SampledAt: 1,
			Value: json.RawMessage(tc.sample), Stale: tc.stale,
		}}})
		if view.Level != tc.want || p.Level != 50 {
			t.Fatal("wrong default", view.Level, tc.want)
		}
	}
}
