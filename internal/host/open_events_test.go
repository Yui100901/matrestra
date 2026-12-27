//go:build iot || rooms || complete

package host

import (
	"bufio"
	"crypto/rand"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/events"
	journalapi "github.com/Yui100901/matrestra/internal/modules/events/contract"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/control"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

type eventReader struct {
	body   io.ReadCloser
	lines  *bufio.Scanner
	cursor string
}

func (w *clientWeb) subscribe(t *testing.T, token, after string, want int) *eventReader {
	t.Helper()
	req := w.openRequest(t, token, "/open/v1/events", "", "")
	if after != "" {
		req.Header.Set("Last-Event-ID", after)
	}
	cli := *w.http
	cli.Timeout = 2 * time.Minute
	res, err := cli.Do(req)
	if err != nil {
		t.Fatal("event transport")
	}
	t.Cleanup(func() { res.Body.Close() })
	if res.StatusCode != want {
		t.Fatalf("event stream got %d want %d", res.StatusCode, want)
	}
	if want != 200 {
		var p api.Problem
		if json.NewDecoder(res.Body).Decode(&p) != nil || want == 410 && p.Code != "resync_required" {
			t.Fatal("stream error shape")
		}
		res.Body.Close()
		return nil
	}
	if !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("stream content type")
	}
	s := &eventReader{body: res.Body, lines: bufio.NewScanner(res.Body)}
	s.frame(t, "ready")
	if s.cursor == "" || after != "" && s.cursor != after {
		t.Fatal("wrong starting mark")
	}
	return s
}

func (s *eventReader) frame(t *testing.T, want string) string {
	t.Helper()
	timer := time.AfterFunc(20*time.Second, func() { s.body.Close() })
	defer timer.Stop()
	var name, id, data string
	for s.lines.Scan() {
		line := s.lines.Text()
		switch {
		case line == "":
			if name == "keepalive" {
				name, id, data = "", "", ""
				continue
			}
			if name != want || data == "" {
				t.Fatalf("got frame %s, expected %s", name, want)
			}
			if want != "resync_required" && (id == "" || id == s.cursor) {
				t.Fatal("non-advancing cursor")
			}
			s.cursor = id
			return data
		case strings.HasPrefix(line, "id: "):
			id = strings.TrimPrefix(line, "id: ")
		case strings.HasPrefix(line, "event: "):
			name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = strings.TrimPrefix(line, "data: ")
		default:
			t.Fatal("unexpected stream line")
		}
	}
	if err := s.lines.Err(); err != nil || want != "eof" {
		t.Fatalf("stream closed waiting for %s", want)
	}
	return ""
}

func eventSample(t *testing.T, h *roomLab, c *terminal.Client, seq int64) device.Observation {
	t.Helper()
	e := device.Observation{ID: rand.Text(), Key: "alert", Value: json.RawMessage(`{"hot":true}`), Quality: "good", Sequence: seq, SampledAt: h.now.UnixMilli()}
	if v, err := c.ReportEvent(t.Context(), e); err != nil || v.Disposition != "event" {
		t.Fatal("event", err, v.Disposition)
	}
	return e
}

// The journal sees A1, B1, A2. An A-only subscription must skip B1,
// while a subscriber to both topics must get the global sequence even
// when the first topic in the selection has the newest event.
func checkEventOrder(t *testing.T, w *clientWeb, space, a, b string) {
	t.Helper()
	ctx := t.Context()
	tx, err := w.db.Read().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	feed := eventService(w.runtime())
	topics := []journalapi.Topic{{NodeID: a, Field: "event.alert"}, {NodeID: b, Field: "event.alert"}}
	tail, err := feed.Tail(ctx, tx, space, topics)
	if err != nil || tail <= 0 {
		t.Fatal("tail", err)
	}
	var after int64
	for _, want := range []string{a, b, a} {
		e, err := feed.Next(ctx, tx, space, topics, after)
		if err != nil || e == nil || e.NodeID != want || e.Cursor <= after {
			t.Fatal("out of order", err)
		}
		after = e.Cursor
	}
	if e, err := feed.Next(ctx, tx, space, topics, after); err != nil || e != nil || after != tail {
		t.Fatal("end", err)
	}
	if last, err := feed.Tail(ctx, tx, space, topics[1:]); err != nil || last <= 0 || last >= tail {
		t.Fatal("wrong topic tail", err)
	}
}

func TestOpenPropertiesAndStreamResumption(t *testing.T) {
	h := withClients(roomDevices(t, []module.Bundle{events.Bundle}, append(clientRights(), "events.read", "events.subscribe", "telemetry.read", "telemetry.events", "events.manage")...))
	advance := h.wireClock()
	w := h.serveClient(t)
	send := h.sender(t)
	d := h.deviceType(t, sensorDefinition())
	role := api.SceneRole{Key: "probe", TypeID: d.ID, Capability: d.Version, Count: 1, Fields: []string{"property.temperature", "property.brightness", "event.alert"}}
	template := h.layout(t, []api.SceneRole{role}, nil, nil)
	user, _, binding := h.operator(t, "delegate", "projects.read", "scenes.read", "scenes.observe", "scenes.subscribe")
	cookie := w.loginUser(t, user)
	app := h.tablet(t)
	bright := api.ClientField{Role: "probe", Field: "property.brightness"}
	alert := api.ClientField{Role: "probe", Field: "event.alert"}
	setup := func(name string) (api.Node, *terminal.Client, api.ClientGrant) {
		n := addNode(t, nodeService(h.roleLab), h.ctx, d, name)
		i := h.room(t, template, name, h.link(t, n, role))
		c := h.enroll(t, send, n)
		g := api.ClientScope{MemberID: user.ID, ProjectID: i.ProjectID, InstanceID: i.ID, BindingRevision: i.Revision, Properties: []api.ClientField{bright}, Events: []api.ClientField{alert}, ExpiresAt: h.now.Add(2 * time.Hour).UnixMilli(), Quota: 5, RatePerMinute: 2, TimeoutSeconds: 5}
		return n, c, *h.edit(t, clientGrant(app, g)).Grant
	}
	n, c, g := setup("甲")
	n2, c2, g2 := setup("乙")
	token := w.exchange(t, cookie, app, g)
	other := w.exchange(t, cookie, app, g2)
	base := "/open/v1/instances/" + g.Scope.InstanceID
	var ops control.Catalog
	w.open(t, token, base+"/operations", "", "").expect(t, 200, &ops)
	if len(ops.Operations) != 0 {
		t.Fatal("property grant exposed operations")
	}
	w.open(t, token, base+"/operations/test/versions/1/invocations", "k", "{}").expect(t, 403, nil)
	w.open(t, other, base+"/properties", "", "").expect(t, 403, nil)
	view := func() control.Property {
		t.Helper()
		r := w.open(t, token, base+"/properties", "", "")
		var out control.Properties
		r.expect(t, 200, &out)
		r.private(t, n.ID, d.ID, "desired", "temperature", "recordId", "receivedAt", "event.alert", token)
		if len(out.Properties) != 1 || out.InstanceID != g.Scope.InstanceID || out.Properties[0].Role != "probe" || out.Properties[0].Index != 1 || out.Properties[0].Field != "property.brightness" {
			t.Fatal("field scope")
		}
		return out.Properties[0]
	}
	if p := view(); p.Quality != "missing" || p.Value != nil || !p.Stale || p.SampledAt != 0 {
		t.Fatal("missing sample")
	}
	reportTemperature(t, h.roomLab, c, "33", 1)
	now := h.now.UnixMilli()
	if _, err := c.ReportProperty(t.Context(), device.Observation{ID: rand.Text(), Key: "brightness", Value: json.RawMessage("0"), SampledAt: now, Sequence: 1, Quality: "good"}); err != nil {
		t.Fatal(err)
	}
	if p := view(); p.Quality != "good" || string(p.Value) != "0" || p.SampledAt != now || p.Stale {
		t.Fatal("lost zero reading", p)
	}
	if err := c.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	if p := view(); p.Quality != "missing" || p.Value != nil || !p.Stale || p.SampledAt != 0 {
		t.Fatal("reading from previous connection", p)
	}
	advance(time.Second)
	now = h.now.UnixMilli()
	if _, err := c.ReportProperty(t.Context(), device.Observation{ID: rand.Text(), Key: "brightness", Value: json.RawMessage("35"), SampledAt: now, Sequence: 1, Quality: "good"}); err != nil {
		t.Fatal(err)
	}
	if p := view(); p.Quality != "good" || string(p.Value) != "35" || p.SampledAt != now || p.Stale {
		t.Fatal("new connection reading", p)
	}
	advance(16 * time.Second)
	if p := view(); !p.Stale || p.SampledAt != now {
		t.Fatal("expiry")
	}
	eventSample(t, h.roomLab, c, 1)
	s := w.subscribe(t, token, "", 200)
	first := s.cursor
	eventSample(t, h.roomLab, c2, 1)
	advance(time.Second)
	a := eventSample(t, h.roomLab, c, 2)
	read := func(s *eventReader, e device.Observation) {
		t.Helper()
		data := s.frame(t, "change")
		reply{body: []byte(data)}.private(t, n.ID, d.ID, e.ID, "recordId", "hot", "value", "cycle", token, g.ID)
		var v control.Event
		if json.Unmarshal([]byte(data), &v) != nil || v.Role != "probe" || v.Index != 1 || v.Field != "event.alert" || v.Kind != "event" || v.SampledAt != e.SampledAt || v.Stale {
			t.Fatal("wrong event projection", v)
		}
	}
	read(s, a)
	checkEventOrder(t, w, w.bearer(t, token, true).Client.Space, n.ID, n2.ID)
	mark := s.cursor
	if first == mark {
		t.Fatal("position unchanged")
	}
	s.body.Close()
	if out, err := c.ReportEvent(t.Context(), a); err != nil || !out.Duplicate {
		t.Fatal("device replay")
	}
	advance(time.Second)
	b := eventSample(t, h.roomLab, c, 3)
	w.subscribe(t, other, mark, 403)
	w.subscribe(t, token, "bad id", 400)
	w.subscribe(t, token, rand.Text(), 410)
	req := w.openRequest(t, token, "/open/v1/events", "", "")
	req.Header.Add("Last-Event-ID", mark)
	req.Header.Add("Last-Event-ID", first)
	w.send(t, req).expect(t, 400, nil)
	renewed := w.exchange(t, cookie, app, g)
	resumed := w.subscribe(t, renewed, mark, 200)
	read(resumed, b)
	point := resumed.cursor
	resumed.body.Close()
	replay := w.subscribe(t, token, mark, 200)
	read(replay, b)
	if point != replay.cursor {
		t.Fatal("replay changed event identifier")
	}
	replay.body.Close()

	// Cursor lifetime is independent of the short access token. An expired
	// cursor must force a new snapshot, never silently resume at the tail.
	advance(31 * time.Minute)
	w.subscribe(t, token, point, 401)
	token = w.exchange(t, w.loginUser(t, user), app, g)
	w.subscribe(t, token, point, 410)
	fresh := w.subscribe(t, token, "", 200)
	if fresh.cursor == point {
		t.Fatal("expired cursor revived")
	}
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	if err := c.Connect(t.Context()); err != nil {
		t.Fatal("reconnect", err)
	}
	eventSample(t, h.roomLab, c, 4)
	fresh.frame(t, "eof")
	w.subscribe(t, token, fresh.cursor, 403)
	w.open(t, token, base+"/properties", "", "").expect(t, 403, nil)
}

func TestOpenThresholdSubscriptionDoesNotImplyRead(t *testing.T) {
	h := clientDevices(t)
	advance := h.wireClock()
	w := h.serveClient(t)
	send := h.sender(t)
	d := h.deviceType(t, sensorDefinition())
	role := api.SceneRole{Key: "probe", TypeID: d.ID, Capability: d.Version, Count: 1, Fields: []string{"property.temperature"}}
	template := h.layout(t, []api.SceneRole{role}, nil, nil)
	n := addNode(t, nodeService(h.roleLab), h.ctx, d, "北侧")
	room := h.room(t, template, "北侧", h.link(t, n, role))
	c := h.enroll(t, send, n)
	journal := eventService(h.runtime())
	status, err := journal.Configure(h.ctx, api.Window{NodeID: n.ID, NodeRevision: n.Revision, Key: "temperature", Above: 30, Below: 28, Seconds: 60, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	worker := work.NewWorker(h.bus)
	journal.Register(worker)
	worker.OnError = func(err error) { t.Error(err) }
	worker.Cycle(t.Context())
	listener, _, _ := h.operator(t, "listener", "projects.read", "scenes.read", "scenes.subscribe")
	app := h.tablet(t)
	grant := api.ClientScope{MemberID: listener.ID, ProjectID: room.ProjectID, InstanceID: room.ID, BindingRevision: room.Revision, Events: []api.ClientField{{Role: "probe", Field: "property.temperature"}}, ExpiresAt: h.now.Add(time.Hour).UnixMilli(), Quota: 2, RatePerMinute: 2, TimeoutSeconds: 2}
	g := *h.edit(t, clientGrant(app, grant)).Grant
	token := w.exchange(t, w.loginUser(t, listener), app, g)
	w.open(t, token, "/open/v1/instances/"+room.ID+"/properties", "", "").expect(t, 403, nil)
	s := w.subscribe(t, token, "", 200)
	high := reportTemperature(t, h.roomLab, c, "31", 1)
	advance(time.Minute)
	worker.Cycle(t.Context())
	data := s.frame(t, "change")
	var msg control.Event
	if json.Unmarshal([]byte(data), &msg) != nil || msg.Kind != "sustained" || msg.Field != "property.temperature" || msg.Stale {
		t.Fatal("threshold event")
	}
	reply{body: []byte(data)}.private(t, high.ID, n.ID, "value", "recordId")
	mark := s.cursor
	s.body.Close()
	reportTemperature(t, h.roomLab, c, "27", 2)
	// A replay must not resurrect an alarm produced by a superseded rule.
	status.Policy.Above = 32
	if _, err := journal.Configure(h.ctx, status.Policy); err != nil {
		t.Fatal(err)
	}
	old := w.subscribe(t, token, mark, 200)
	old.frame(t, "resync_required")
	old.frame(t, "eof")
	fresh := w.subscribe(t, token, "", 200)
	remove := appChange(app, "revoke")
	remove.GrantID = g.ID
	h.edit(t, remove)
	fresh.frame(t, "eof")
	w.subscribe(t, token, fresh.cursor, 401)
}
