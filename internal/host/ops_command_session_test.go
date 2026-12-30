package host

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	op "github.com/Yui100901/matrestra/internal/modules/ops/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func sessionChange(session, uuid string, nodes ...string) api.OpsChange {
	d := sampleOps()
	d.Nodes, d.Batches, d.Threshold = nodes, []int{len(nodes)}, 1
	return api.OpsChange{Action: "run", Session: session, RequestID: uuid, Definition: d}
}

func TestOpsSessionPendingReceipt(t *testing.T) {
	r := operations(t)
	s := r.svc
	ch := sessionChange("new", "5fc357d9-5e3e-477e-8bf9-5091e14b6615", "a", "b")
	plan, err := s.Preview(r.actor, ch)
	if err != nil || plan.ExpectedRunID == "" || plan.ExpectedRunID == plan.ID || plan.ExpectedRunID == ch.RequestID {
		t.Fatal("missing prospective receipt", err)
	}
	lookup := api.OpsSessionQuery{Run: plan.ExpectedRunID}
	if _, err := s.CommandSession(r.actor, lookup); err == nil {
		t.Fatal("preflight exposed an uncommitted run")
	}
	ticket, err := s.Review(r.actor, api.OpsReview{ID: plan.ID})
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := s.Apply(r.actor, api.OpsApply{ID: plan.ID, Token: ticket.Token})
	if err != nil || receipt.RunID != plan.ExpectedRunID {
		t.Fatal("unexpected receipt", err)
	}
	for range 2 {
		v, err := s.CommandSession(r.actor, lookup)
		if err != nil || v.Run != receipt.RunID || v.Session != receipt.RunID || len(v.Rounds) != 1 {
			t.Fatal("unresolved session", err)
		}
	}
	if _, err := s.Preview(r.actor, ch); !errors.Is(err, access.ErrConflict) {
		t.Fatal("duplicate request not rejected", err)
	}
	ch.Session = ""
	ch.RequestID = "7c01d0ab-1ea2-42ad-ad54-7a14ba0cf252"
	other, err := s.Preview(r.actor, ch)
	if err != nil || other.ExpectedRunID != "" {
		t.Fatal("non-session preview included a receipt", err)
	}
}

func TestOpsCommandSessionAuthorizationCursorAndStop(t *testing.T) {
	r := operations(t)
	s := r.svc
	_, other, _ := r.operator(t, "terminalreader", "ops.read", "ops.command", "ssh.read", "ssh.use")
	command := sessionChange("new", "880b3eee-f501-4b0b-b38e-11b52a089ad1", "a", "b")
	command.Definition.Batches = []int{1, 1}
	id := applyOps(t, s, r.actor, command).RunID
	overlap := sessionChange(id, "880b3eee-f501-4b0b-b38e-11b52a089ad9", "b")
	proposal, err := s.Preview(r.actor, overlap)
	if err != nil {
		t.Fatal(err)
	}
	ticket, err := s.Review(r.actor, api.OpsReview{ID: proposal.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(r.actor, api.OpsApply{ID: proposal.ID, Token: ticket.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("overlapping session", err)
	}
	read := func(after int) (api.OpsCommandSession, error) {
		return s.CommandSession(r.actor, api.OpsSessionQuery{Run: id, After: after})
	}
	check := func(cond bool, msg string) {
		t.Helper()
		if !cond {
			t.Error(msg)
		}
	}
	if _, err := s.CommandSession(other, api.OpsSessionQuery{Run: id}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("other member", err)
	}
	if _, err := s.CommandStop(other, api.OpsCommandStop{Run: id}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("other operator", err)
	}
	if _, err := s.CommandStop(r.actor, api.OpsCommandStop{Run: id, Node: "foreign"}); err == nil {
		t.Fatal("unrelated receiver")
	}
	if _, err := read(1); err == nil {
		t.Fatal("future cursor accepted")
	}
	if v, err := read(0); err != nil || len(v.Targets) != 2 || v.Session != id || len(v.Echo) != 0 {
		t.Fatal(v, err)
	} else if len(v.Busy) != 2 || v.Busy[0].Node != "a" || v.Busy[1].Node != "b" || v.Busy[0].Run != id || v.Busy[1].Run != id {
		t.Fatal("reservations must follow the original target order", v.Busy)
	}
	original := s.Invoke
	s.Invoke = func(ctx context.Context, c op.Call, guard op.Guard) (api.OpsResult, error) {
		if c.Check {
			return original(ctx, c, guard)
		}
		if c.Progress == nil || c.Target.Binding.NodeID != "a" {
			t.Error("unexpected dispatch")
			return api.OpsResult{}, access.ErrConflict
		}
		check(c.Progress("ready\npassword=never-render\n", "token=private-value\n"), "first update")
		v, err := read(0)
		raw, _ := json.Marshal(v)
		check(err == nil && len(v.Echo) == 1 && v.After == 1 && v.Targets[0].Status == "inflight" && strings.Contains(string(raw), "ready") &&
			!strings.Contains(string(raw), "never-render") && !strings.Contains(string(raw), "private-value"), "unsafe projection")
		check(c.Progress("second\n", ""), "second update")
		v, err = read(1)
		check(err == nil && v.After == 2 && len(v.Echo) == 1 && v.Echo[0].Output == "second\n", "incremental output")
		stop, err := s.CommandStop(r.actor, api.OpsCommandStop{Run: id, Node: "a"})
		check(err == nil && stop.Accepted == 1, "stop active")
		stop, err = s.CommandStop(r.actor, api.OpsCommandStop{Run: id})
		check(err == nil && stop.Accepted == 1, "stop pending")
		stop, err = s.CommandStop(r.actor, api.OpsCommandStop{Run: id})
		check(err == nil && stop.Accepted == 0, "duplicate stop")
		check(!c.Progress("late\n", ""), "echo after stop")
		return api.OpsResult{Status: "stopped", Exit: -1, Output: "ready\npassword=never-render"}, nil
	}
	v := r.cycle(t, id)
	if v.Summary.Status == "running" {
		v = r.cycle(t, id)
	}
	if v.Summary.Status != "stopped" || v.Summary.CommandStops != 2 || v.Results[0].Attempt != 1 || v.Results[1].Attempt != 0 || strings.Contains(v.Results[0].Output, "never-render") {
		t.Fatal("terminal outcome", v.Summary, v.Results)
	}
	if after, err := read(2); err != nil || len(after.Echo) != 0 || after.Status != "stopped" {
		t.Fatal(after, err)
	}
	s.Invoke = original
	second := sessionChange(id, "880b3eee-f501-4b0b-b38e-11b52a089ad2", "a")
	id2 := applyOps(t, s, r.actor, second).RunID
	if id == id2 {
		t.Fatal("reused receipt")
	}
	v = r.cycle(t, id2)
	if v.Summary.Status != "success" || v.Summary.Session != id || len(v.Results) != 1 {
		t.Fatal(v.Summary)
	}
	if poll, err := s.CommandSession(r.actor, api.OpsSessionQuery{Run: id2}); err != nil || len(poll.Definition.Nodes) != 2 || len(poll.Rounds) != 2 || poll.Rounds[0].Command != "uptime" {
		t.Fatal(poll, err)
	}
	second.RequestID = "880b3eee-f501-4b0b-b38e-11b52a089ad3"
	second.Definition.Nodes = []string{"c"}
	if _, err := s.Preview(r.actor, second); err == nil {
		t.Fatal("expanded frozen session")
	}
	second.Definition.Nodes = []string{"a"}
	if _, err := s.Preview(other, second); err == nil {
		t.Fatal("session takeover")
	}
	r.version++
	if _, err := read(0); err == nil {
		t.Fatal("old binding")
	}
	if _, err := s.Preview(r.actor, second); err == nil {
		t.Fatal("session survived credential change")
	}
	for _, run := range []string{id, id2} {
		v, err := s.Detail(r.actor, api.OpsRef{ID: run})
		if err != nil || !v.OutputHidden || v.Summary.ID != run || len(v.History) == 0 {
			t.Fatal("old credentials did not hide transcripts", run, err)
		}
		for _, attempt := range append(v.Results, v.History...) {
			if attempt.Output != "" || attempt.Stderr != "" {
				t.Fatal("old command output was exposed")
			}
		}
	}
}

func TestOpsCommandSessionHidesReceiptsAfterRevocation(t *testing.T) {
	r := operations(t)
	s := r.svc
	command := sessionChange("new", "880b3eee-f501-4b0b-b38e-11b52a089ad6", "a")
	id := applyOps(t, s, r.actor, command).RunID
	original := s.Invoke
	s.Invoke = func(ctx context.Context, c op.Call, g op.Guard) (api.OpsResult, error) {
		if c.Check {
			return original(ctx, c, g)
		}
		if !c.Progress("receipt-marker\n", "stderr-marker\n") {
			t.Error("stream unavailable")
		}
		return api.OpsResult{Status: "success", Output: "receipt-marker", Stderr: "stderr-marker"}, nil
	}
	v := r.cycle(t, id)
	if v.Summary.Status != "success" || v.OutputHidden || len(v.Results) != 1 || len(v.History) != 1 ||
		v.Results[0].Output != "receipt-marker" || v.History[0].Stderr != "stderr-marker" {
		t.Fatal("authorized receipt missing", v)
	}
	me, err := r.s.Me(r.actor)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.s.Withdraw(r.admin, withdraw(r.binding)); err != nil {
		t.Fatal(err)
	}
	r.bind(t, me.Member, r.create(t, "receipt-reader", "ops.read"), nodes.Scope(api.Node{ID: "a", Kind: "server"}))
	if _, err := s.CommandSession(r.actor, api.OpsSessionQuery{Run: id}); err == nil {
		t.Fatal("read-only member saw live output")
	}
	if _, err := s.CommandStop(r.actor, api.OpsCommandStop{Run: id}); err == nil {
		t.Fatal("read-only member could request stop")
	}
	v, err = s.Detail(r.actor, api.OpsRef{ID: id})
	raw, _ := json.Marshal(v)
	if err != nil || !v.OutputHidden || v.Summary.Status != "success" || len(v.Results) != 1 || len(v.History) != 1 ||
		v.Results[0].Status != "success" || strings.Contains(string(raw), "-marker") {
		t.Fatal("revoked receipt", string(raw), err)
	}
}

func TestOpsCommandSessionAuditsRevocationBeforeDispatch(t *testing.T) {
	r := operations(t)
	me, err := r.s.Me(r.actor)
	if err != nil {
		t.Fatal(err)
	}
	id := applyOps(t, r.svc, r.actor, sessionChange("new", "880b3eee-f501-4b0b-b38e-11b52a089ad7", "a")).RunID
	// Keep access to status only. The worker must check the grant again,
	// before writing a dispatch record or contacting the host.
	if err = r.s.Withdraw(r.admin, withdraw(r.binding)); err != nil {
		t.Fatal(err)
	}
	r.bind(t, me.Member, r.create(t, "queued-reader", "ops.read"), nodes.Scope(api.Node{ID: "a", Kind: "server"}))
	v := r.cycle(t, id)
	if v.Summary.Status != "blocked" || !v.OutputHidden || len(r.calls) != 0 || len(v.History) != 0 {
		t.Fatal("unexpected dispatch after revocation", v.Summary, r.calls)
	}
	records, err := r.bus.History(t.Context(), me.Space.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	blocked := 0
	for _, entry := range records {
		switch entry.Action {
		case "ops.dispatch":
			t.Fatal("revoked command was dispatched")
		case "ops.blocked":
			if entry.Target != id || entry.Subject != v.Summary.Member || entry.Outcome != "failed" {
				t.Fatal("wrong audit attribution", entry)
			}
			blocked++
		}
	}
	if blocked != 1 {
		t.Fatalf("want exactly one final blocked audit, got %d", blocked)
	}
}

func TestOpsCommandSessionRejectsRiskAndLostStopReceipt(t *testing.T) {
	r := operations(t)
	ch := sessionChange("new", "880b3eee-f501-4b0b-b38e-11b52a089ad4", "a", "b")
	ch.Definition.Batches = []int{1, 1}
	for _, kind := range []string{"restart", "offline", "write", "read"} {
		invalid := ch
		invalid.Definition.Kind = kind
		invalid.Definition.Command = ""
		if _, err := r.svc.Preview(r.actor, invalid); err == nil {
			t.Fatal("unsupported session", kind)
		}
	}
	invalid := ch
	invalid.FileSource = &api.OpsFileSource{Mode: "reload", Path: "service.ini"}
	if _, err := r.svc.Preview(r.actor, invalid); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("file reload cannot bypass its digest check via a session", err)
	}
	invalid = ch
	invalid.Action = "save"
	if _, err := r.svc.Preview(r.actor, invalid); err == nil {
		t.Fatal("scheduled session")
	}
	id := applyOps(t, r.svc, r.actor, ch).RunID
	r.svc.Invoke = func(ctx context.Context, c op.Call, g op.Guard) (api.OpsResult, error) {
		if _, err := r.svc.CommandStop(r.actor, api.OpsCommandStop{Run: id}); err != nil {
			t.Error(err)
		}
		if c.Progress("", "") {
			t.Error("missing cancellation")
		}
		return api.OpsResult{}, context.DeadlineExceeded
	}
	v := r.cycle(t, id)
	if v.Summary.Status != "review" || v.Results[0].Status != "unknown" || v.Summary.CommandStops != 1 || v.Summary.Stopped > 0 {
		t.Fatal("lost acknowledgment cannot confirm stop", v.Summary)
	}
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "resolve", Run: v.Summary.OpsRef, Node: "a", Outcome: "success", Evidence: "operator-check"})
	resolved, err := r.svc.Detail(r.actor, api.OpsRef{ID: id})
	if err != nil || resolved.Summary.Status != "stopped" || resolved.Summary.Unconfirmed != 0 {
		t.Fatal("partial cancellation blocked reconciliation", resolved.Summary, err)
	}
}

func TestOpsCommandSessionStopBeforeDispatch(t *testing.T) {
	r := operations(t)
	ch := sessionChange("new", "880b3eee-f501-4b0b-b38e-11b52a089ad5", "a", "b")
	id := applyOps(t, r.svc, r.actor, ch).RunID
	if stop, err := r.svc.CommandStop(r.actor, api.OpsCommandStop{Run: id}); err != nil || stop.Accepted != 2 {
		t.Fatal(stop, err)
	}
	v := r.cycle(t, id)
	if v.Summary.Status != "stopped" || v.Summary.Pending != 0 || v.Summary.CommandStops != 2 || len(r.calls) != 0 {
		t.Fatal(v.Summary, r.calls)
	}
}

func TestOpsCommandSessionContinueOnReadyServer(t *testing.T) {
	r := operations(t)
	s := r.svc
	ch := sessionChange("new", "880b3eee-f501-4b0b-b38e-11b52a089a01", "a", "b")
	ch.Definition.Batches = []int{1, 1}
	root := applyOps(t, s, r.actor, ch).RunID
	first := r.cycle(t, root)
	if first.Summary.Status != "running" || first.Results[0].Status != "success" || first.Results[1].Status != "pending" {
		t.Fatal(first.Summary)
	}
	read := func(id string) api.OpsCommandSession {
		t.Helper()
		v, err := s.CommandSession(r.actor, api.OpsSessionQuery{Run: id})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	review := func(next api.OpsChange) api.OpsApply {
		t.Helper()
		proposal, err := s.Preview(r.actor, next)
		if err != nil {
			t.Fatal(err)
		}
		grant, err := s.Review(r.actor, api.OpsReview{ID: proposal.ID})
		if err != nil {
			t.Fatal(err)
		}
		return api.OpsApply{ID: proposal.ID, Token: grant.Token}
	}
	conflict := func(q api.OpsApply) {
		t.Helper()
		if _, err := s.Apply(r.actor, q); !errors.Is(err, access.ErrConflict) {
			t.Fatal("reservation was bypassed", err)
		}
	}
	if v := read(root); len(v.Busy) != 1 || v.Busy[0].Node != "b" || v.Busy[0].Run != root || v.Hold != "" {
		t.Fatal(v.Busy, v.Hold)
	}
	conflict(review(sessionChange(root, "880b3eee-f501-4b0b-b38e-11b52a089a02", "b")))
	broadcast := sessionChange(root, "880b3eee-f501-4b0b-b38e-11b52a089a03", "a", "b")
	conflict(review(broadcast))
	// Another tab already reviewed a command while a was still ready.
	stale := review(sessionChange(root, "880b3eee-f501-4b0b-b38e-11b52a089a04", "a"))
	single := applyOps(t, s, r.actor, sessionChange(root, "880b3eee-f501-4b0b-b38e-11b52a089a05", "a")).RunID
	conflict(stale)
	for _, id := range []string{root, single} {
		if v := read(id); len(v.Busy) != 2 || v.Session != root {
			t.Fatal(id, v.Busy)
		}
	}
	// Stopping one round cannot cancel a command in the other.
	if v, err := s.CommandStop(r.actor, api.OpsCommandStop{Run: root}); err != nil || v.Accepted != 1 {
		t.Fatal(v, err)
	}
	if v := read(single); len(v.Busy) != 1 || v.Busy[0].Run != single || v.Busy[0].Node != "a" {
		t.Fatal(v.Busy)
	}
	for range 3 {
		if len(read(single).Busy) == 0 {
			break
		}
		r.cycle(t, single)
	}
	if v := read(single); v.Status != "success" || len(v.Busy) != 0 || len(r.calls) != 2 || r.calls[0] != "a" || r.calls[1] != "a" {
		t.Fatal(v.Status, v.Busy, r.calls)
	}
}
func TestOpsCommandSessionUncertainReceiptBlocksSiblings(t *testing.T) {
	r := operations(t)
	r.unknown = "b"
	root := applyOps(t, r.svc, r.actor, sessionChange("new", "880b3eee-f501-4b0b-b38e-11b52a089a11", "a", "b")).RunID
	current := r.cycle(t, root)
	if current.Summary.Status != "review" {
		t.Fatal(current.Summary)
	}
	lookup, err := r.svc.CommandSession(r.actor, api.OpsSessionQuery{Run: root})
	if err != nil || lookup.Hold != root {
		t.Fatal("missing hold", lookup.Hold, err)
	}
	cmd := sessionChange(root, "880b3eee-f501-4b0b-b38e-11b52a089a12", "a")
	p, err := r.svc.Preview(r.actor, cmd)
	if err != nil {
		t.Fatal(err)
	}
	ticket, err := r.svc.Review(r.actor, api.OpsReview{ID: p.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Apply(r.actor, api.OpsApply{ID: p.ID, Token: ticket.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("unresolved sibling did not block", err)
	}
}
