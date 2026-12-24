//go:build rooms || complete

package host

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/protocol/control"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

func (h *floorLab) evidence(t *testing.T, c roomClient, id, state string) api.SceneCall {
	t.Helper()
	v := h.result(t, id, state)
	if v.AppID != c.app.ID || v.Subject != c.user.ID || v.Source != "APP" || len(v.Calls) != 1 {
		t.Fatal("application identity")
	}
	var count int
	err := h.db.Read().QueryRowContext(t.Context(), `SELECT count(*) FROM audit_records
 WHERE actor=? AND subject=? AND outcome='ok' AND ((action='clients.access' AND target=?) OR (action='scenes.accept' AND cause=?))`, c.app.ID, c.user.ID, c.grant.ID, id).Scan(&count)
	if err != nil || count != 2 {
		t.Fatal("grant audit", count, err)
	}
	root := v.Calls[0]
	if root.Kind == "flow" {
		h.auditCount(t, id, "engine.start", root.RunID, 1)
	}
	for _, target := range root.Targets {
		if target.State == "skipped" {
			continue
		}
		h.auditCount(t, id, "scenes.target", target.ID, 1)
		dispatched := 0
		if target.SentAt != 0 {
			dispatched = 1
		}
		h.auditCount(t, target.ID, "actions.dispatch", target.NodeID, dispatched)
		if target.State == "succeeded" {
			h.auditCount(t, target.ID, "actions.result.succeeded", target.NodeID, 1)
		}
		if target.Confirmation == "confirmed" {
			h.auditCount(t, target.ID, "actions.confirm", target.NodeID, 1)
		}
		t.Logf("app=%s invocation=%s run=%s role=%s/%d receipt=%s outcome=%s confirmation=%s", c.app.Registration.Name, id, root.RunID, target.Role, target.Ordinal, target.ID, target.State, target.Confirmation)
	}
	return root
}

func receiveLight(t *testing.T, c *terminal.Client, brightness int) *device.Command {
	t.Helper()
	cmd, err := c.PullAction(t.Context())
	if err != nil || cmd == nil || string(cmd.Inputs) != fmt.Sprintf(`{"brightness":%d}`, brightness) {
		t.Fatal("expected light command", brightness, err)
	}
	if _, err := c.ReceiveAction(t.Context(), cmd.ActionRef); err != nil {
		t.Fatal(err)
	}
	noCommand(t, c)
	return cmd
}
func (h *floorLab) settleLight(t *testing.T, c *terminal.Client, cmd *device.Command, seq int64) {
	t.Helper()
	if _, err := c.ReportResult(t.Context(), success(cmd)); err != nil {
		t.Fatal(err)
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal(cmd.Inputs, &data); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Second)
	if out, err := c.ReportProperty(t.Context(), device.Observation{ID: rand.Text(), Key: "brightness", Value: data["brightness"], Quality: "good", Sequence: seq, SampledAt: h.now.UnixMilli()}); err != nil || out.Disposition != "current" {
		t.Fatal("report", err, out.Disposition)
	}
}

func (h *floorLab) lighting(t *testing.T, tablet, wall roomClient) {
	t.Helper()
	one, two := &h.rooms[0], &h.rooms[1]
	const key = "floor-visit"
	a := h.accepted(t, tablet.token, openPath(one.dim), key, `{"brightness":62}`)
	if retry := h.accepted(t, tablet.token, openPath(one.dim), key, `{"brightness":62}`); retry != a {
		t.Fatal("replaced intent")
	}
	h.open(t, tablet.token, openPath(one.dim), key, `{"brightness":50}`).expect(t, 409, nil)
	b := h.accepted(t, wall.token, openPath(two.dim), key, `{"brightness":35}`)
	h.open(t, tablet.token, b.StatusURL, "", "").expect(t, 403, nil)
	h.open(t, wall.token, a.StatusURL, "", "").expect(t, 403, nil)
	h.settleLight(t, one.front, receiveLight(t, one.front, 62), 1)
	h.settleLight(t, two.front, receiveLight(t, two.front, 35), 1)
	for _, p := range []struct {
		c roomClient
		a control.Accepted
	}{{tablet, a}, {wall, b}} {
		v := h.publicResult(t, p.c.token, p.a)
		if v.State != "success" || v.Targets[0].Confirmation != "confirmed" {
			t.Fatal("control result")
		}
		h.evidence(t, p.c, p.a.ID, "success")
	}
	noCommand(t, one.front)
	noCommand(t, two.front)

	meet := h.accepted(t, tablet.token, openPath(one.meeting), "meeting-first", "{}")
	main := receiveLight(t, one.front, 65)
	side := receiveLight(t, one.side, 30)
	h.settleLight(t, one.front, main, 2)
	v := h.publicResult(t, tablet.token, meet)
	if v.State != "running" || len(v.Targets) != 3 || v.Targets[0].State != "succeeded" || v.Targets[1].State != "received" || v.Targets[2].Reason != "offline" {
		t.Fatal("delayed and offline", v)
	}
	h.advance(3 * time.Second)
	h.settleLight(t, one.side, side, 1)
	v = h.publicResult(t, tablet.token, meet)
	if v.State != "partial" || v.Targets[1].Confirmation != "confirmed" || v.Targets[2].State != "skipped" {
		t.Fatal("partial", v)
	}
	h.evidence(t, tablet, meet.ID, "partial")

	stream := h.subscribe(t, tablet.token, "", 200)
	inFlight := h.accepted(t, tablet.token, openPath(one.meeting), "meeting-revoke", "{}")
	issued := receiveLight(t, one.front, 65)
	remove := appChange(tablet.app, "revoke")
	remove.GrantID = tablet.grant.ID
	h.edit(t, remove)
	stream.frame(t, "eof")
	h.subscribe(t, tablet.token, stream.cursor, 401)
	h.open(t, tablet.token, inFlight.StatusURL, "", "").expect(t, 401, nil)
	h.open(t, tablet.token, openPath(one.dim), "after", `{"brightness":42}`).expect(t, 401, nil)
	noCommand(t, one.side)
	waiting := h.result(t, inFlight.ID, "running").Calls[0].Targets
	if waiting[0].State != "received" || waiting[1].SentAt != 0 || waiting[1].State != "blocked" {
		t.Fatal("revocation did not stop queued work")
	}
	h.advance(11 * time.Second)
	unknown := h.evidence(t, tablet, inFlight.ID, "unknown")
	if unknown.Targets[0].ID != issued.OperationID || unknown.Targets[0].Reason != "timeout" {
		t.Fatal("lost in-flight evidence")
	}
	if _, err := one.front.ReportResult(t.Context(), success(issued)); err != nil {
		t.Fatal(err)
	}
	if h.result(t, inFlight.ID, "unknown").Calls[0].Targets[0].LateOutcome != "succeeded" {
		t.Fatal("missing late result")
	}
	h.auditCount(t, issued.OperationID, "actions.late.succeeded", unknown.Targets[0].NodeID, 1)
	noCommand(t, one.front)
	h.publicResult(t, wall.token, b)

	// Replace one binding without touching either the template or graph.
	// An old grant and an old cursor cannot follow the replacement.
	fresh := h.authorizeRoom(t, tablet, one, true)
	h.subscribe(t, fresh.token, stream.cursor, 403)
	old := one.front
	previous := one.dim
	newLamp := h.newDevice(t, h.light, "light-01-replacement")
	link := h.link(t, newLamp, h.layout.Roles[1])
	binding := one.instance
	binding.Bindings = append([]api.SceneBinding(nil), binding.Bindings...)
	for i, b := range binding.Bindings {
		if b.Role == "front" {
			binding.Bindings[i] = link
		}
	}
	changed := h.change(t, api.SceneChange{Action: "bind", Instance: &binding})
	one.instance = *changed.Instance
	one.front = h.enroll(t, h.send, newLamp)
	h.state(t, fresh.grant, "blocked")
	h.open(t, fresh.token, openPath(previous), "stale", `{"brightness":52}`).expect(t, 403, nil)
	h.publishRoom(t, one, 2)
	if one.hot.GraphID != two.hot.GraphID || one.hot.GraphVersion != two.hot.GraphVersion || one.instance.Revision != 2 || two.instance.Revision != 1 {
		t.Fatal("replacement affected shared graph")
	}
	remove.GrantID = fresh.grant.ID
	h.edit(t, remove)
	restored := h.authorizeRoom(t, tablet, one, true)
	h.open(t, restored.token, openPath(previous), "stale", `{"brightness":52}`).expect(t, 403, nil)
	h.open(t, restored.token, inFlight.StatusURL, "", "").expect(t, 403, nil)
	replacement := h.accepted(t, restored.token, openPath(one.dim), "replacement", `{"brightness":52}`)
	noCommand(t, old)
	h.settleLight(t, one.front, receiveLight(t, one.front, 52), 1)
	h.evidence(t, restored, replacement.ID, "success")
	h.publicResult(t, wall.token, b)
	h.bearer(t, tablet.token, false)
	t.Logf("binding=2 graph=%s/v%d revoked=%s status=unknown late=succeeded queued=blocked replacement=%s", one.hot.GraphID, one.hot.GraphVersion, inFlight.ID, replacement.ID)
	for _, c := range []roomClient{restored, wall} {
		h.edit(t, appChange(c.app, "disable"))
		h.bearer(t, c.token, false)
	}
	var active, unknownCount int
	err := h.db.Read().QueryRowContext(t.Context(), `SELECT
        (SELECT count(*) FROM client_grants WHERE revoked_at=0) +
        (SELECT count(*) FROM client_sessions) +
        (SELECT count(*) FROM client_consents) +
        (SELECT count(*) FROM scene_locks) +
        (SELECT count(*) FROM scene_slots),
        (SELECT count(*) FROM scene_invocations WHERE state='unknown')`).Scan(&active, &unknownCount)
	if err != nil || active != 0 || unknownCount != 1 {
		t.Fatal("cleanup and unresolved evidence", active, unknownCount, err)
	}
	t.Log("cleanup: no active grants, sessions, approvals, locks or slots; one unknown retained for review")
}
