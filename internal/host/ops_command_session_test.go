package host

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	op "github.com/Yui100901/matrestra/internal/modules/ops/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func sessionChange(session, uuid string, nodes ...string) api.OpsChange {
	d := sampleOps()
	d.Nodes, d.Batches, d.Threshold = nodes, []int{len(nodes)}, 1
	return api.OpsChange{Action: "run", Session: session, RequestID: uuid, Definition: d}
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
