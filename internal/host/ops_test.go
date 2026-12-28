package host

import (
	"context"
	"database/sql"
	"errors"
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/logs"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/modules/ops"
	op "github.com/Yui100901/matrestra/internal/modules/ops/app"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain/constraints"
	"github.com/Yui100901/matrestra/internal/modules/services"
	"github.com/Yui100901/matrestra/internal/modules/ssh"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/hostpolicy"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"slices"
	"sync"
	"testing"
	"time"
)

type opsLab struct {
	*roleLab
	svc           *op.Service
	actor         context.Context
	binding       api.Binding
	worker        *work.Worker
	version       int64
	mu            sync.Mutex
	calls         []string
	fail, unknown string
}

func operations(t *testing.T, optional ...module.Bundle) *opsLab {
	t.Helper()
	return operationsWithManifest(t, ops.Bundle, optional...)
}

func operationsWithManifest(t *testing.T, installed module.Bundle, optional ...module.Bundle) *opsLab {
	t.Helper()
	bundles := []module.Bundle{catalog.Bundle, nodes.Bundle, vault.Bundle, ssh.Bundle, services.Bundle, logs.Bundle, installed}
	h := featureFixture(t, append(bundles, optional...)...)
	_, actor, binding := h.operator(t, "operator", "ops.read", "ops.command", "ops.file_read", "ops.file_write", "ops.lifecycle", "ops.schedule", "ops.reconcile", "ssh.read", "ssh.use")
	r := &opsLab{roleLab: h, actor: actor, binding: binding, worker: work.NewWorker(h.bus), version: 1}
	r.svc = &op.Service{Runtime: h.runtime(), Commands: []string{"uptime"}, Lifecycle: true, ConfigVersion: "v1",
		Freeze: func(_ context.Context, _ *sql.Tx, _ access.Subject, id string) (contract.Target, error) {
			return contract.Target{Binding: api.SSHBinding{SSHRef: api.SSHRef{NodeID: id, NodeRevision: 1, Revision: 1}, SSHConfig: api.SSHConfig{User: "ci", Version: r.version}, Trusted: api.SSHIdentity{Fingerprint: "host-" + id}}}, nil
		},
		Resolve: func(_ context.Context, _ *sql.Tx, _ string, id string) (api.NodeDetail, error) {
			return api.NodeDetail{Node: api.Node{ID: id, Kind: "server", Revision: 1, Name: id}}, nil
		},
		Impact: func(_ context.Context, _ *sql.Tx, _ access.Subject, id string) ([]string, error) {
			return []string{"service-" + id}, nil
		},
		Invoke: func(ctx context.Context, c op.Call, guard op.Guard) (api.OpsResult, error) {
			if err := h.db.Write(ctx, guard); err != nil {
				return api.OpsResult{}, err
			}
			if !c.Check {
				id := c.Target.Binding.NodeID
				r.mu.Lock()
				r.calls = append(r.calls, id)
				r.mu.Unlock()
				if id == r.fail {
					return api.OpsResult{Status: "failed", Exit: 75, Retryable: true}, nil
				}
				if id == r.unknown {
					return api.OpsResult{}, context.DeadlineExceeded
				}
			}
			if c.Definition.Kind == "write" {
				v := api.OpsResult{Status: "success", Before: "missing", After: "missing", Changed: true}
				if !c.Check {
					v.After = constraints.FileDigest(c.Definition.Content)
				}
				return v, nil
			}
			return api.OpsResult{Status: "success", Before: "before", After: "after", Output: "uptime\ntoken=private"}, nil
		}}
	r.svc.Register(r.worker)
	r.worker.OnError = func(err error) { t.Error(err) }
	return r
}
func sampleOps() api.OpsDefinition {
	return api.OpsDefinition{Name: "分批验证", Kind: "command", Command: "uptime", Nodes: []string{"a", "b", "c", "d", "e"}, Batches: []int{1, 2, 2}, Threshold: 1}
}
func applyOps(t *testing.T, s *op.Service, ctx context.Context, ch api.OpsChange) api.OpsReceipt {
	t.Helper()
	p, err := s.Preview(ctx, ch)
	if err != nil {
		t.Fatal(ch.Action, "preflight", err)
	}
	d := p.Definition
	direct := ch.Action == "save" && d.Cron == "" && p.Previous == nil && len(p.Affected) == 0 || ch.Action == "run" && d.Kind == "read"
	high := (ch.Action == "run" || ch.Action == "resume" || ch.Action == "retry") && (d.Kind == "restart" || d.Kind == "offline")
	if p.RequiresConfirmation == direct || p.RequiresProof != high {
		t.Fatal("incorrect preview class", p.Action, d.Kind)
	}
	in := api.OpsApply{ID: p.ID}
	if !direct {
		if _, err := s.Apply(ctx, in); !errors.Is(err, access.ErrDenied) {
			t.Fatal("missing ticket", ch.Action, err)
		}
		review := api.OpsReview{ID: p.ID}
		if high {
			if _, err := s.Review(ctx, review); err == nil {
				t.Fatal("missing proof", ch.Action)
			}
			review.Proof = operatorProof()
		}
		ticket, err := s.Review(ctx, review)
		if err != nil {
			t.Fatal(ch.Action, "review", err)
		}
		in.Token = ticket.Token
	}
	out, err := s.Apply(ctx, in)
	if err != nil {
		t.Fatal(ch.Action, "apply", err)
	}
	if _, err = s.Apply(ctx, in); err == nil {
		t.Fatal("duplicate", ch.Action)
	}
	return out
}
func (r *opsLab) cycle(t *testing.T, id string) api.OpsDetail {
	t.Helper()
	r.worker.Cycle(t.Context())
	d, err := r.svc.Detail(r.actor, api.OpsRef{ID: id})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestOpsBatchesAndRecovery(t *testing.T) {
	r := operations(t)
	r.fail = "a"
	id := applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: sampleOps()}).RunID
	d := r.cycle(t, id)
	if d.Summary.Status != "paused" || d.Summary.Pending != 4 || len(r.calls) != 1 || d.Results[0].Exit != 75 {
		t.Fatal(d.Summary, r.calls)
	}
	r.fail = ""
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "retry", Run: d.Summary.OpsRef})
	d = r.cycle(t, id)
	if !slices.Equal(r.calls, []string{"a", "a"}) || d.Summary.Pending != 4 || d.Results[0].Attempt != 2 || d.Results[0].Output != "uptime\n[已脱敏]" {
		t.Fatal("retry", d.Summary, r.calls)
	}
	r.unknown = "b"
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "resume", Run: d.Summary.OpsRef})
	d = r.cycle(t, id)
	if len(r.calls) != 4 || d.Summary.Unconfirmed != 1 || d.Summary.Status != "review" || d.Summary.Pending != 2 {
		t.Fatal("lost", d.Summary, r.calls)
	}
	for _, action := range []string{"retry", "resume"} {
		if _, err := r.svc.Preview(r.actor, api.OpsChange{Action: action, Run: d.Summary.OpsRef}); !errors.Is(err, access.ErrConflict) {
			t.Fatal(action, err)
		}
	}
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "resolve", Run: d.Summary.OpsRef, Node: "b", Outcome: "success", Evidence: "ticket-9"})
	d = r.cycle(t, id)
	if len(r.calls) != 4 || d.Summary.Unconfirmed != 0 {
		t.Fatal("reissued", d.Summary)
	}
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "resume", Run: d.Summary.OpsRef})
	d = r.cycle(t, id)
	if len(r.calls) != 6 || d.Summary.Status != "success" || len(d.History) != 7 {
		t.Fatal("finish", d.Summary, r.calls, len(d.History))
	}
	r.unknown = ""
	r.fail = "c"
	id = applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: sampleOps()}).RunID
	r.cycle(t, id)
	d = r.cycle(t, id)
	if len(r.calls) != 9 || d.Summary.Status != "paused" || d.Summary.Pending != 2 {
		t.Fatal("second threshold", r.calls, d.Summary)
	}
}
func TestOpsFreezePermissionsAndSchedule(t *testing.T) {
	r := operations(t)
	d := sampleOps()
	ch := api.OpsChange{Action: "run", Definition: d}
	p, err := r.svc.Preview(r.actor, ch)
	if err != nil {
		t.Fatal(err)
	}
	r.version++
	if _, err = r.svc.Review(r.actor, api.OpsReview{ID: p.ID}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("revision", err)
	}
	_, reader, _ := r.operator(t, "inspector", "ops.read", "ops.file_read", "ssh.read", "ssh.use")
	for _, kind := range []string{"read", "write", "command"} {
		file := sampleOps()
		if kind != "command" {
			file.Kind, file.Command, file.Path = kind, "", "app.conf"
		}
		_, err := r.svc.Preview(reader, api.OpsChange{Action: "run", Definition: file})
		if (err == nil) != (kind == "read") {
			t.Fatal(kind, err)
		}
	}
	d.Cron, d.Zone, d.Missed = "* * * * *", "Asia/Shanghai", "skip"
	plan := applyOps(t, r.svc, r.actor, api.OpsChange{Action: "save", Definition: d}).PlanID
	q := api.WeekQuery{Day: "2026-12-23", Zone: "Asia/Shanghai"}
	week, err := r.svc.Week(r.actor, q)
	if err != nil || len(week.Items) != 1 || week.Items[0].ID != plan || !slices.Equal(week.Items[0].Targets, d.Nodes) || len(week.Items[0].Starts) != 7*24*60 {
		t.Fatal("plan week", err)
	}
	if other, err := r.svc.Week(reader, q); err != nil || len(other.Items) != 0 {
		t.Fatal("plan owner", err)
	}
	d.Missed = "once"
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "save", Definition: d})
	lifecycle := sampleOps()
	lifecycle.Kind, lifecycle.Command = "restart", ""
	p, err = r.svc.Preview(r.actor, api.OpsChange{Action: "run", Definition: lifecycle})
	if err != nil || !slices.Contains(p.Targets[0].Plans, plan) || p.Targets[0].Services[0] != "service-a" {
		t.Fatal("impact", err)
	}
	r.worker.Cycle(t.Context())
	r.now = r.now.Add(5 * time.Minute)
	restarted := work.NewWorker(r.bus)
	r.svc.Register(restarted)
	restarted.OnError = func(err error) { t.Error(err) }
	for range 6 {
		restarted.Cycle(t.Context())
	}
	list, err := r.svc.List(r.actor)
	if err != nil || len(list.Ticks) != 2 || len(list.Runs) != 1 || list.Runs[0].Status != "success" || len(r.calls) != 5 {
		t.Fatal("schedule", err, list.Ticks, list.Runs)
	}
	if !slices.ContainsFunc(list.Ticks, func(v api.OpsTick) bool { return v.PlanID == plan && v.Status == "missed" }) {
		t.Fatal("missing missed record")
	}
	p, err = r.svc.Preview(r.actor, ch)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.s.Withdraw(r.admin, withdraw(r.binding)); err != nil {
		t.Fatal(err)
	}
	if _, err = r.svc.Review(r.actor, api.OpsReview{ID: p.ID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("withdrawn", err)
	}
}
func TestOpsLostReceiptDoesNotRepeat(t *testing.T) {
	r := operations(t)
	r.fail = "a"
	id := applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: sampleOps()}).RunID
	j, err := r.bus.Claim(t.Context(), "crashed", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	handler := r.worker.Handlers[work.Route{Module: "ops", Name: "batch"}]
	if _, err = handler(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(2 * time.Minute)
	d := r.cycle(t, id)
	if len(r.calls) != 1 || d.Summary.Pending != 4 || d.Summary.Status != "paused" {
		t.Fatal("replayed", r.calls, d.Summary)
	}
}

func (r *opsLab) protectProduction(fingerprint string) {
	hosts := []hostpolicy.Host{{Space: "different", Fingerprint: fingerprint, Stage: "production"}}
	r.svc.Protect = func(_ context.Context, _ *sql.Tx, target contract.Target, kind string) error {
		if !hostpolicy.AllowsOperation(hosts, target.Binding.Trusted.Fingerprint, kind) {
			return access.ErrDenied
		}
		return nil
	}
}

func TestOpsProductionBlockAtPreviewAndDispatch(t *testing.T) {
	r := operations(t)
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: sampleOps()})
	r.protectProduction("host-a")
	r.worker.Cycle(t.Context())
	if len(r.calls) != 0 {
		t.Fatal("queued writes", r.calls)
	}
	for _, kind := range []string{"read", "command", "write", "restart", "offline"} {
		d := sampleOps()
		d.Kind = kind
		if kind != "command" {
			d.Command = ""
		}
		if kind == "write" || kind == "read" {
			d.Path = "app.conf"
		}
		_, err := r.svc.Preview(r.actor, api.OpsChange{Action: "run", Definition: d})
		if kind == "read" && err != nil || kind != "read" && !errors.Is(err, access.ErrDenied) {
			t.Fatal(kind, err)
		}
	}
}
