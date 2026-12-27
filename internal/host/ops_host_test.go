package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func singleHost(t *testing.T) (*opsLab, api.OpsHostCommand) {
	t.Helper()
	r := operations(t)
	_, r.actor, r.binding = r.operator(t, "single", "nodes.read", "ssh.read", "ssh.use", "ops.read", "ops.command", "ops.reconcile")
	r.svc.Commands = []string{"uptime", "clock"}
	r.svc.Catalog = []api.OpsCommand{
		{ID: "uptime", ReadOnly: true, TimeoutSeconds: 8},
		{ID: "clock", TimeoutSeconds: 3, Presets: []api.OpsCommandPreset{{ID: "utc", Label: "世界时"}}},
	}
	r.svc.Candidate = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (contract.Target, string, error) {
		target, err := r.svc.Freeze(ctx, tx, a, id)
		return target, "", err
	}
	page, err := r.svc.Host(r.actor, api.OpsHostQuery{NodeID: "server", Page: 1})
	if err != nil || page.Target == nil || len(page.Commands) != 2 || len(page.Runs) != 0 || len(r.calls) != 0 {
		t.Fatal("initial host state", err)
	}
	return r, api.OpsHostCommand{Target: *page.Target, Version: page.Version, Command: "uptime", RequestID: "single-command-01"}
}

func TestOpsHostOnlyOneJob(t *testing.T) {
	r, cmd := singleHost(t)
	if _, err := r.svc.HostReview(r.actor, cmd); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("read-only asked for a ticket", err)
	}
	apply := func(in api.OpsHostCommand) (api.OpsReceipt, error) {
		return r.svc.HostApply(r.actor, api.OpsHostApply{Change: in})
	}
	out, err := apply(cmd)
	if err != nil || out.RunID == "" {
		t.Fatal("first submission", err)
	}
	if next, err := apply(cmd); err != nil || next != out {
		t.Fatal("lost the original receipt", err)
	}
	other := cmd
	other.Target.NodeID = "other"
	if _, err := apply(other); !errors.Is(err, access.ErrConflict) {
		t.Fatal("request key moved to a different target", err)
	}
	d := r.cycle(t, out.RunID)
	if d.Host == nil || d.Summary.HostNode != cmd.Target.NodeID || d.Summary.Status != "success" ||
		d.Results[0].DurationMs == 0 || d.Results[0].Output != "uptime\n[已脱敏]" {
		t.Fatal("missing direct host receipt")
	}
	if next, err := apply(cmd); err != nil || next != out {
		t.Fatal("completed command reissued", err)
	}
	r.worker.Cycle(t.Context())
	if len(r.calls) != 1 {
		t.Fatal("duplicate dispatch")
	}
	_, auditor, _ := r.operator(t, "hostaudit", "platform.audit")
	if d.Host.Cause != out.RunID {
		t.Fatal("missing public audit key")
	}
	audit, err := r.s.SearchAudit(auditor, api.AuditQuery{Field: "cause", Query: out.RunID})
	if err != nil || len(audit.Items) < 4 {
		t.Fatal("missing related target, acceptance, dispatch or result", err)
	}
	if private, err := r.s.SearchAudit(auditor, api.AuditQuery{Field: "cause", Query: cmd.RequestID}); err != nil || len(private.Items) != 0 {
		t.Fatal("projected a private request key", err)
	}
	list, err := r.svc.List(r.actor)
	if err != nil || len(list.Runs) != 1 || list.Runs[0] != d.Summary {
		t.Fatal("missing from operations history", err)
	}
	_, peer, _ := r.operator(t, "peer", "nodes.read", "ssh.read", "ops.read")
	if _, err := r.svc.Detail(peer, api.OpsRef{ID: out.RunID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("another member saw output", err)
	}
	if view, err := r.svc.Host(peer, api.OpsHostQuery{NodeID: "server", Page: 1}); err != nil ||
		len(view.Runs) != 0 || len(view.Commands) != 0 || view.Blocked != "permission" {
		t.Fatal("reader received commands or receipts", err)
	}
	if _, err := r.svc.HostApply(peer, api.OpsHostApply{Change: cmd}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reader could execute", err)
	}
}

func TestOpsHostImpactAndDispatchValidation(t *testing.T) {
	r, cmd := singleHost(t)
	cmd.Command, cmd.Preset = "clock", "utc"
	in := api.OpsHostApply{Change: cmd}
	if _, err := r.svc.HostApply(r.actor, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("missing impact ticket", err)
	}
	ticket, err := r.svc.HostReview(r.actor, cmd)
	if err != nil || len(r.calls) != 0 {
		t.Fatal("unexpected effect in confirmation", err)
	}
	in.Token = ticket.Token
	for _, mutate := range []func(*api.OpsHostCommand){
		func(v *api.OpsHostCommand) { v.Command = "other" },
		func(v *api.OpsHostCommand) { v.Preset = "other" },
		func(v *api.OpsHostCommand) { v.Preset = "" },
		func(v *api.OpsHostCommand) { v.RequestID = "single-command-02" },
		func(v *api.OpsHostCommand) { v.Version = "v2" },
		func(v *api.OpsHostCommand) { v.Target.Revision++ },
		func(v *api.OpsHostCommand) { v.Target.NodeRevision++ },
		func(v *api.OpsHostCommand) { v.Target.NodeID = "other" },
	} {
		bad := in
		mutate(&bad.Change)
		if _, err := r.svc.HostApply(r.actor, bad); err == nil {
			t.Fatal("changed impact accepted")
		}
	}
	out, err := r.svc.HostApply(r.actor, in)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := r.svc.HostApply(r.actor, in); err != nil || again != out {
		t.Fatal("repeated click enqueued another job", err)
	}
	r.version++
	if d := r.cycle(t, out.RunID); d.Summary.Status != "blocked" || len(r.calls) != 0 {
		t.Fatal("changed credential sent")
	}
}

func TestOpsHostRevokedBeforeDispatch(t *testing.T) {
	r, cmd := singleHost(t)
	out, err := r.svc.HostApply(r.actor, api.OpsHostApply{Change: cmd})
	if err != nil {
		t.Fatal(err)
	}
	if err = r.s.Withdraw(r.admin, withdraw(r.binding)); err != nil {
		t.Fatal(err)
	}
	r.worker.Cycle(t.Context())
	if len(r.calls) != 0 {
		t.Fatal("revoked dispatch")
	}
	if _, err := r.svc.Detail(r.actor, api.OpsRef{ID: out.RunID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked user retained output", err)
	}
}
