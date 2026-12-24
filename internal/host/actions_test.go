//go:build sensors || complete

package host

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions"
	control "github.com/Yui100901/matrestra/internal/modules/actions/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

func controls(t *testing.T, h *roleLab) *control.Service {
	t.Helper()
	s, err := actionService(t.Context(), h.runtime(), h.key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func dim(n api.Node) api.ActionIntent {
	return api.ActionIntent{NodeID: n.ID, NodeRevision: n.Revision, Capability: n.Version, Action: "dim", InputsJSON: `{"brightness":60}`, TimeoutSeconds: 30}
}
func submitAction(t *testing.T, s *control.Service, ctx context.Context, in api.ActionIntent) api.DeviceAction {
	t.Helper()
	v, err := s.Preview(ctx, in)
	if err != nil || v.NodeName == "" || v.ID == "" || v.Intent != in {
		t.Fatal(v, err)
	}
	req := api.ApplyAction{PreviewID: v.ID}
	if v.Risk == "high" {
		if _, err := s.Apply(ctx, req); err == nil {
			t.Fatal("no proof")
		}
		ticket, err := s.Review(ctx, api.ActionReview{PreviewID: v.ID, Proof: operatorProof()})
		if err != nil {
			t.Fatal(err)
		}
		req.Token = ticket.Token
	}
	o, err := s.Apply(ctx, req)
	if err != nil || o.ID == "" || o.State != "queued" || o.Attempt != "" || o.Preview != v {
		t.Fatal(o, err)
	}
	again, err := s.Apply(ctx, req)
	if err != nil || again.ID != o.ID {
		t.Fatal(again, err)
	}
	return o
}
func poll(t *testing.T, h *sensorLab, want string) *device.Command {
	t.Helper()
	cmd, err := h.client.PullAction(t.Context())
	if err != nil || want == "" && cmd != nil || want != "" && (cmd == nil || cmd.OperationID != want || cmd.Target != h.node.ID) {
		t.Fatal("pull", want, cmd, err)
	}
	return cmd
}
func success(cmd *device.Command) device.ActionResult {
	return device.ActionResult{ActionRef: cmd.ActionRef, Execution: device.Execution{Outcome: "succeeded", Outputs: json.RawMessage("{}")}}
}
func TestHTTPSActionsDeliveryAndConfirmation(t *testing.T) {
	h := sensorFixture(t, actions.Bundle)
	s := controls(t, h.roleLab)
	ctx := t.Context()
	_, actor, _ := h.operator(t, "controller", "actions.read", "actions.run")
	in := dim(h.node)
	if _, err := s.Preview(h.viewer, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal(err)
	}
	for _, value := range []string{`{"brightness":101}`, `{"brightness":-1}`, `{"brightness":3,"url":"https://example.test"}`, `{"brightness":"60"}`, `{"brightness":60,"target":"other"}`, `{}`} {
		bad := in
		bad.InputsJSON = value
		if _, err := s.Preview(actor, bad); !errors.Is(err, access.ErrInvalid) {
			t.Fatal(value, err)
		}
	}
	bad := in
	bad.EndpointID = rand.Text()
	if _, err := s.Preview(actor, bad); !errors.Is(err, access.ErrConflict) {
		t.Fatal(err)
	}
	if page, err := s.List(actor, api.ActionQuery{NodeID: h.node.ID}); err != nil || len(page.Items) != 0 {
		t.Fatal(page, err)
	}
	h.report(t, h.value("brightness", "60", 1), "current")
	o := submitAction(t, s, actor, in)
	cmd := poll(t, h, o.ID)
	if cmd.Action != "dim" || string(cmd.Inputs) != in.InputsJSON || cmd.Generation != o.Preview.Generation {
		t.Fatal(cmd)
	}
	poll(t, h, "")
	ack, err := h.client.ReceiveAction(ctx, cmd.ActionRef)
	if err != nil || ack.State != "received" || ack.Confirmation != "pending" {
		t.Fatal(ack, err)
	}
	for _, change := range []func(*device.ActionResult){func(r *device.ActionResult) { r.Generation++ }, func(r *device.ActionResult) { r.Attempt = rand.Text() }, func(r *device.ActionResult) { r.Target = rand.Text() }} {
		result := success(cmd)
		change(&result)
		_, err = h.client.ReportResult(ctx, result)
		expectRejection(t, err, device.BusinessDenied)
	}
	wrong := success(cmd)
	wrong.Outputs = json.RawMessage(`{"unexpected":true}`)
	_, err = h.client.ReportResult(ctx, wrong)
	expectRejection(t, err, device.Invalid)
	for range 2 {
		state, err := h.client.ReportResult(ctx, success(cmd))
		if err != nil || state.State != "succeeded" || state.Confirmation != "pending" {
			t.Fatal(state, err)
		}
	}
	h.advance(time.Second)
	report := h.value("brightness", "60", 2)
	report.Retained = true
	h.report(t, report, "history")
	state, err := h.client.QueryAction(ctx, o.ID)
	if err != nil || state.Confirmation != "pending" {
		t.Fatal(state, err)
	}
	h.advance(time.Second)
	r := h.report(t, h.value("brightness", "60", 3), "current")
	current, err := s.Get(actor, api.ActionRef{ID: o.ID})
	if err != nil || current.Attempts != 1 || current.Confirmation != "confirmed" || current.ReadingID != r.RecordID || current.ReceivedAt == 0 || current.FinishedAt == 0 {
		t.Fatal(current, err)
	}
	if _, err := s.Get(h.viewer, api.ActionRef{ID: o.ID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal(err)
	}
	_, err = h.client.ReportResult(ctx, device.ActionResult{ActionRef: cmd.ActionRef, Execution: device.Execution{Outcome: "failed"}})
	expectRejection(t, err, device.Conflict)
	if err := h.client.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	_, err = h.client.ReportResult(ctx, success(cmd))
	expectRejection(t, err, device.BusinessDenied)
	if got, err := h.client.QueryAction(ctx, o.ID); err != nil || got.State != "succeeded" || got.Confirmation != "confirmed" {
		t.Fatal(got, err)
	}
}

func TestHTTPSActionsInFlightReceiptAfterStop(t *testing.T) {
	h := sensorFixture(t, actions.Bundle)
	s := controls(t, h.roleLab)
	_, ctx, _ := h.operator(t, "tester", "actions.read", "actions.run")
	op := submitAction(t, s, ctx, dim(h.node))
	cmd := poll(t, h, op.ID)
	h.activate(t, "actions", false)
	if _, err := h.client.PullAction(t.Context()); err == nil {
		t.Fatal("pull while disabled")
	}
	out, err := h.client.ReportResult(t.Context(), success(cmd))
	if err != nil || out.State != "succeeded" {
		t.Fatal(out, err)
	}
	h.activate(t, "actions", true)
	poll(t, h, "")
	if got, err := s.Get(ctx, api.ActionRef{ID: op.ID}); err != nil || got.Attempts != 1 || got.State != "succeeded" {
		t.Fatal(got, err)
	}
}

func TestHTTPSActionsRecheck(t *testing.T) {
	h := sensorFixture(t, actions.Bundle)
	s := controls(t, h.roleLab)
	_, read, _ := h.operator(t, "review", "actions.read")
	_, actor, b := h.operator(t, "writer", "actions.read", "actions.run")
	in := dim(h.node)
	v, err := s.Preview(actor, in)
	if err != nil {
		t.Fatal(err)
	}
	o := submitAction(t, s, actor, in)
	if err := h.s.Withdraw(h.admin, withdraw(b)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(actor, api.ApplyAction{PreviewID: v.ID}); err == nil {
		t.Fatal("revoked preview")
	}
	poll(t, h, "")
	if got, err := s.Get(read, api.ActionRef{ID: o.ID}); err != nil || got.State != "blocked" || got.Attempts != 0 {
		t.Fatal(got, err)
	}
	_, actor, _ = h.operator(t, "renewed", "actions.read", "actions.run")
	v, err = s.Preview(actor, in)
	if err != nil {
		t.Fatal(err)
	}
	o = submitAction(t, s, actor, in)
	if err = h.client.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Apply(actor, api.ApplyAction{PreviewID: v.ID}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("generation", err)
	}
	poll(t, h, "")
	if got, err := s.Get(read, api.ActionRef{ID: o.ID}); err != nil || got.State != "blocked" || got.Attempts != 0 {
		t.Fatal(got, err)
	}
	o = submitAction(t, s, actor, in)
	h.activate(t, "actions", false)
	if _, err := h.client.PullAction(t.Context()); err == nil {
		t.Fatal("disabled pull")
	}
	h.activate(t, "actions", true)
	poll(t, h, "")
	if got, err := s.Get(read, api.ActionRef{ID: o.ID}); err != nil || got.State != "cancelled" {
		t.Fatal(got, err)
	}
}

func restartSensor(t *testing.T, h *sensorLab) {
	t.Helper()
	h.stop()
	h.reopen()
	h.s = newAccounts(t, h.lab)
	h.advance = h.wireClock()
	send, _, _, stop := startChannel(t, h.roleLab)
	h.redirect(send)
	h.stop = stop
	h.svc = telemetryService(h.runtime())
}

func TestHTTPSActionsRecoveryAndLateResult(t *testing.T) {
	h := sensorFixture(t, actions.Bundle)
	s := controls(t, h.roleLab)
	_, actor, _ := h.operator(t, "operator", "actions.read", "actions.run", "actions.reconcile", "actions.high")
	in := dim(h.node)
	in.Action, in.InputsJSON = "reset", "{}"
	o := submitAction(t, s, actor, in)
	restartSensor(t, h)
	cmd := poll(t, h, o.ID)
	restartSensor(t, h)
	poll(t, h, "")
	s = controls(t, h.roleLab)
	w := work.NewWorker(h.bus)
	w.OnError = func(err error) { t.Fatal(err) }
	s.Register(w)
	w.Cycle(t.Context())
	h.advance(31 * time.Second)
	w.Cycle(t.Context())
	poll(t, h, "")
	state, err := h.client.QueryAction(t.Context(), o.ID)
	if err != nil || state.State != "unknown" {
		t.Fatal(state, err)
	}
	ticket, err := s.ReviewCheck(actor, api.ActionCheck{ID: o.ID, Finding: "executed", Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	result, err := h.client.ReportResult(t.Context(), success(cmd))
	if err != nil || result.State != "unknown" {
		t.Fatal(result, err)
	}
	apply := api.ApplyCheck{ID: o.ID, Finding: "executed", Token: ticket.Token}
	if _, err := s.CheckResult(actor, apply); err == nil {
		t.Fatal("ignored new evidence")
	}
	ticket, err = s.ReviewCheck(actor, api.ActionCheck{ID: o.ID, Finding: "executed", Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	apply.Token = ticket.Token
	v, err := s.CheckResult(actor, apply)
	if err != nil || v.LateOutcome != "succeeded" || v.State != "unknown" || v.Finding != "executed" || v.Attempts != 1 {
		t.Fatal(v, err)
	}
	poll(t, h, "")
	submitAction(t, s, actor, dim(h.node))
	j, err := terminal.OpenJournal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	final, err := h.client.HandleNext(t.Context(), j, func(_ context.Context, v device.Command) device.Execution { return success(&v).Execution })
	if err != nil || final.State != "succeeded" {
		t.Fatal(final, err)
	}
}
