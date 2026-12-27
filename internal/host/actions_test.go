//go:build iot || rooms || sensors || complete

package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions"
	actionapp "github.com/Yui100901/matrestra/internal/modules/actions/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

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
	ref := api.NodeRef{ID: h.node.ID}
	receipts, err := s.Receipts(actor, ref)
	want := api.ActionReceipt{ID: o.ID, Action: "dim", Source: "manual", State: "succeeded", Stage: "finished", At: current.FinishedAt, Confirmed: true}
	if err != nil || receipts.NodeID != ref.ID || len(receipts.Items) != 1 || receipts.Items[0] != want {
		t.Fatal("confirmed receipt", receipts, err)
	}
	if denied, err := s.Receipts(h.viewer, ref); !errors.Is(err, access.ErrDenied) || denied.NodeID != "" || len(denied.Items) != 0 {
		t.Fatal("read without actions.read", denied, err)
	}
	query := api.ActionQuery{NodeID: h.node.ID, ReadingID: r.RecordID}
	if linked, err := s.List(actor, query); err != nil || len(linked.Items) != 1 || linked.Items[0].ID != o.ID {
		t.Fatal("missing confirmed action", linked, err)
	}
	if linked, err := s.List(h.viewer, query); !errors.Is(err, access.ErrDenied) || len(linked.Items) != 0 {
		t.Fatal("action exposed", linked, err)
	}
	query.ReadingID = rand.Text()
	if linked, err := s.List(actor, query); err != nil || len(linked.Items) != 0 {
		t.Fatal("unrelated action", linked, err)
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

func TestHTTPSActionsRecentReceipts(t *testing.T) {
	h := sensorFixture(t, actions.Bundle)
	s := controls(t, h.roleLab)
	_, runner, _ := h.operator(t, "receiptactor", "actions.read", "actions.run")
	_, reader, _ := h.operator(t, "receiptreader", "actions.read")
	ref := api.NodeRef{ID: h.node.ID}
	if page, err := s.Receipts(reader, ref); err != nil || page.NodeID != ref.ID || page.Items == nil || len(page.Items) != 0 {
		t.Fatal("empty history", page, err)
	}
	// Keep the clock fixed to check stable admission ordering.
	var ids []string
	for range 4 {
		o := submitAction(t, s, runner, dim(h.node))
		cmd := poll(t, h, o.ID)
		if _, err := h.client.ReportResult(t.Context(), success(cmd)); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, o.ID)
	}
	page, err := s.Receipts(reader, ref)
	if err != nil || len(page.Items) != 3 {
		t.Fatal("bounded history", page, err)
	}
	for i, v := range page.Items {
		if v.ID != ids[len(ids)-i-1] || v.Action != "dim" || v.State != "succeeded" || v.Stage != "finished" || v.Confirmed || v.Checked {
			t.Fatal("receipt order or status", page.Items, ids)
		}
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

func TestHTTPSPermissionTargetUsesInspectorScope(t *testing.T) {
	h := sensorFixture(t, actions.Bundle)
	member, viewer, _ := h.operator(t, "watch", "nodes.read", "actions.read")
	inspector, ctx, _ := h.operator(t, "city", "iam.roles", "iam.bindings", "iam.members")
	mine, err := h.s.Capabilities(viewer)
	if err != nil {
		t.Fatal(err)
	}
	ref := api.ObjectRef{Module: "actions", ID: h.node.ID}
	var scope api.Scope
	for _, item := range mine.Objects {
		if item.ID == ref.ID && item.Module == ref.Module {
			if item.Name != h.node.Name {
				t.Fatal("missing own label", item.Name)
			}
			scope = item.Scope
		}
	}
	if scope.Node == "" {
		t.Fatal("missing node")
	}
	if _, err := h.s.Delegate(h.admin, api.Delegate{MemberID: inspector.ID, Permission: "actions.read", Scope: scope}); err != nil {
		t.Fatal(err)
	}
	check := func(expected string) {
		t.Helper()
		auth, err := h.s.Authorization(ctx)
		if err != nil || len(auth.Targets) != 1 || auth.Targets[0].Name != expected {
			t.Fatal("picker", auth.Targets, err)
		}
		preview, err := h.s.EffectivePermissions(ctx, api.PermissionQuery{MemberID: member.ID, Target: &ref})
		if err != nil || len(preview) != 1 || len(preview[0].Objects) != 1 || preview[0].Objects[0].Name != expected {
			t.Fatal("preview", preview, err)
		}
	}
	check("")
	binding := h.bind(t, inspector, h.create(t, "设备名", "nodes.read"), scope)
	check(h.node.Name)
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	check("")
}

func TestHTTPSActionTaskVisibilityAndPaging(t *testing.T) {
	h := sensorFixture(t, actions.Bundle)
	s := controls(t, h.roleLab)
	_, viewer, _ := h.operator(t, "checkreader", "actions.read")
	err := s.Run(viewer, "actions.tasks", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		for i := range 34 {
			space, node, source, id := a.Space, h.node.ID, "manual", rand.Text()
			switch i {
			case 0:
				space = rand.Text()
			case 1:
				node = rand.Text()
			case 2:
				source = "batch"
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO action_operations(id,space_id,member_id,request_id,source,parent,accepted_at,deadline,plan) VALUES(?,?,?,?,?,'',1,2,'{}')`, id, space, a.Member, id, source); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO action_targets(operation_id,space_id,node_id,device_id,generation,state,deadline,finished_at,finding,confirm_key,confirmation) VALUES(?,?,?,'lamp',1,'unknown',2,3,'executed','','none')`, id, space, node); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := s.Tasks(viewer, api.TaskQuery{})
	if err != nil || page.Total != 31 || !page.More || len(page.Items) != 30 {
		t.Fatal(page, err)
	}
	last := page.Items[29]
	next, err := s.Tasks(viewer, api.TaskQuery{Before: last.UpdatedAt, ID: last.ID, State: "finished"})
	if err != nil || next.Total != 31 || next.More || len(next.Items) != 1 || next.Items[0].ID >= last.ID {
		t.Fatal(next, err)
	}
	if _, err := s.Tasks(viewer, api.TaskQuery{Before: 1}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal(err)
	}
	if denied, err := s.Tasks(h.viewer, api.TaskQuery{}); (err != nil && !errors.Is(err, access.ErrDenied)) || denied.Total != 0 || denied.More || len(denied.Items) > 0 {
		t.Fatal("unauthorized task", denied, err)
	}
}

func TestHTTPSActionsRecoveryAndLateResult(t *testing.T) {
	h := sensorFixture(t, actions.Bundle)
	s := controls(t, h.roleLab)
	_, actor, _ := h.operator(t, "operator", "actions.read", "actions.run", "actions.reconcile", "actions.high")
	in := dim(h.node)
	stale, err := s.Preview(actor, in)
	if err != nil {
		t.Fatal(err)
	}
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
	storedState := func() string {
		t.Helper()
		var state string
		if err := h.db.Read().QueryRow("SELECT state FROM action_targets WHERE operation_id=?", o.ID).Scan(&state); err != nil {
			t.Fatal(err)
		}
		return state
	}
	before := storedState()
	receipts, err := s.Receipts(actor, api.NodeRef{ID: h.node.ID})
	if err != nil || len(receipts.Items) != 1 || receipts.Items[0].State != "overdue" || before != "sent" || storedState() != before {
		t.Fatal("reading a receipt must not expire an operation", before, receipts, err)
	}
	w.Cycle(t.Context())
	poll(t, h, "")
	state, err := h.client.QueryAction(t.Context(), o.ID)
	if err != nil || state.State != "unknown" {
		t.Fatal(state, err)
	}
	ticket, err := s.ReviewCheck(actor, api.ActionCheck{ID: o.ID, Finding: "executed"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := h.client.ReportResult(t.Context(), success(cmd))
	if err != nil || result.State != "unknown" {
		t.Fatal(result, err)
	}
	if _, err = s.Preview(h.viewer, dim(h.node)); !errors.Is(err, access.ErrDenied) {
		t.Fatal("leaked blocker", err)
	}
	if _, err = s.Preview(actor, dim(h.node)); !errors.Is(err, actionapp.ErrReconcile) {
		t.Fatal("accepted new preview", err)
	}
	if _, err = s.Apply(actor, api.ApplyAction{PreviewID: stale.ID}); !errors.Is(err, actionapp.ErrReconcile) {
		t.Fatal("accepted stale preview", err)
	}
	poll(t, h, "")
	pending, err := s.Tasks(actor, api.TaskQuery{State: "pending"})
	if err != nil || pending.Total != 1 || len(pending.Items) != 1 || pending.Items[0].ID != o.ID || pending.Items[0].Object != h.node.ID {
		t.Fatal(pending, err)
	}
	apply := api.ApplyCheck{ID: o.ID, Finding: "executed", Token: ticket.Token}
	if _, err := s.CheckResult(actor, apply); err == nil {
		t.Fatal("ignored new evidence")
	}
	ticket, err = s.ReviewCheck(actor, api.ActionCheck{ID: o.ID, Finding: "executed"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CheckResult(actor, api.ApplyCheck{ID: o.ID, Finding: "executed"}); err == nil {
		t.Fatal("missing impact consent")
	}
	if _, err := s.CheckResult(actor, api.ApplyCheck{ID: o.ID, Finding: "not_executed", Token: ticket.Token}); err == nil {
		t.Fatal("finding not bound")
	}
	apply.Token = ticket.Token
	v, err := s.CheckResult(actor, apply)
	if err != nil || v.LateOutcome != "succeeded" || v.State != "unknown" || v.Finding != "executed" || v.Attempts != 1 {
		t.Fatal(v, err)
	}
	if _, err := s.CheckResult(actor, apply); err == nil {
		t.Fatal("replayed finding")
	}
	if page, err := s.Tasks(actor, api.TaskQuery{State: "pending"}); err != nil || page.Total != 0 {
		t.Fatal(page, err)
	}
	if page, err := s.Tasks(actor, api.TaskQuery{State: "finished"}); err != nil || page.Total != 1 || page.Items[0].Status != "executed" {
		t.Fatal(page, err)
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
