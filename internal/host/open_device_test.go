//go:build iot || rooms || complete

package host

import (
	"crypto/rand"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/protocol/control"
	"github.com/Yui100901/matrestra/protocol/device"
)

func TestOpenRestrictedCommandReceiptsAndUnknown(t *testing.T) {
	h := clientDevices(t)
	advance := h.wireClock()
	w := h.serveClient(t)
	op, lamp := h.single(t, h.sender(t))
	original := openPath(op)
	op.Source = "APP"
	op.Ref.Version++
	h.publish(t, op)
	user, _, _ := h.operator(t, "delegate", "projects.read", "scenes.read", "scenes.run")
	app := h.tablet(t)
	scope := h.scope(user, op)
	ceiling := float64(70)
	scope.Operations[0].Inputs[0].Maximum = &ceiling
	scope.TimeoutSeconds, scope.Quota = 10, 2
	g := *h.edit(t, clientGrant(app, scope)).Grant
	token := w.exchange(t, w.loginUser(t, user), app, g)
	path := openPath(op)
	var cat control.Catalog
	w.open(t, token, "/open/v1/instances/"+op.Ref.InstanceID+"/operations", "", "").expect(t, 200, &cat)
	if len(cat.Operations) != 1 || cat.Operations[0].Version != op.Ref.Version || *cat.Operations[0].Inputs[0].Maximum != 70 {
		t.Fatal("unscoped input range")
	}
	const body = `{"brightness":62}`
	w.open(t, token, original, "deny", body).expect(t, 403, nil)
	w.open(t, token, strings.Replace(path, op.Ref.InstanceID, "foreign", 1), "deny", body).expect(t, 403, nil)
	for _, bad := range []string{`{}`, `null`, `{"brightness":65.1}`, `{"brightness":71}`, `{"brightness":62,"brightness":62}`, `{"brightness":"62"}`, `{"brightness":62,"nodeId":"remote"}`, `{"brightness":62,"target":"other"}`, `{"brightness":62,"source":"RESOURCE_EVENT"}`, `{"brightness":62,"token":"x"}`, `{"brightness":62}{}`, strings.Repeat(" ", 16384) + body} {
		w.open(t, token, path, "a", bad).expect(t, 400, nil)
	}
	noCommand(t, lamp)
	a := w.accepted(t, token, path, "a", body)
	if again := w.accepted(t, token, path, "a", body); again != a {
		t.Fatal("duplicate")
	}
	w.open(t, token, path, "a", `{"brightness":50}`).expect(t, 409, nil)
	// A busy device rejects a second admission and rolls its charge back.
	w.open(t, token, path, "b", body).expect(t, 409, nil)
	target := func(want string) control.Target {
		t.Helper()
		v := w.publicResult(t, token, a)
		if len(v.Targets) != 1 || v.Targets[0].Role != "lamp" || v.Targets[0].Index != 1 || v.Targets[0].State != want {
			t.Fatal("target", v, want)
		}
		return v.Targets[0]
	}
	if target("queued").SentAt != 0 {
		t.Fatal("premature delivery")
	}
	cmd, err := lamp.PullAction(t.Context())
	if err != nil || cmd == nil || string(cmd.Inputs) != body {
		t.Fatal("first pull", err)
	}
	noCommand(t, lamp)
	if target("sent").SentAt == 0 {
		t.Fatal("missing sent timestamp")
	}
	w.open(t, token, a.StatusURL, "", "").private(t, cmd.OperationID, cmd.Target, "一号灯", app.ID, user.ID, g.ID)
	if _, err := lamp.ReceiveAction(t.Context(), cmd.ActionRef); err != nil {
		t.Fatal(err)
	}
	if target("received").ReceivedAt == 0 {
		t.Fatal("missing receipt")
	}
	if _, err := lamp.ReportResult(t.Context(), success(cmd)); err != nil {
		t.Fatal(err)
	}
	if target("succeeded").Confirmation != "pending" {
		t.Fatal("premature confirmation")
	}
	advance(time.Second)
	if _, err := lamp.ReportProperty(t.Context(), device.Observation{ID: rand.Text(), Key: "brightness", Value: json.RawMessage("62"), SampledAt: h.now.UnixMilli(), Sequence: 1, Quality: "good"}); err != nil {
		t.Fatal(err)
	}
	if t1 := target("succeeded"); t1.Confirmation != "confirmed" || t1.ConfirmedAt == 0 {
		t.Fatal("missing confirmation", t1)
	}
	a = w.accepted(t, token, path, "b", body)
	cmd, err = lamp.PullAction(t.Context())
	if err != nil || cmd == nil {
		t.Fatal("second pull", err)
	}
	advance(11 * time.Second)
	if v := w.publicResult(t, token, a); v.State != "unknown" || v.Targets[0].State != "unknown" || v.Targets[0].Reason != "timeout" {
		t.Fatal("timeout not distinguished", v)
	}
	if again := w.accepted(t, token, path, "b", body); again != a {
		t.Fatal("resubmitted after timeout")
	}
	w.open(t, token, path, "c", body).expect(t, 429, nil)
	noCommand(t, lamp)
	if _, err := lamp.ReportResult(t.Context(), success(cmd)); err != nil {
		t.Fatal(err)
	}
	if target("unknown").LateOutcome != "succeeded" {
		t.Fatal("lost late result")
	}
	noCommand(t, lamp)
	h.change(t, api.SceneChange{Action: "disable", Ref: &op.Ref})
	w.open(t, token, path, "d", body).expect(t, 403, nil)
	w.open(t, token, a.StatusURL, "", "").expect(t, 403, nil)
	noCommand(t, lamp)
}
