package host

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	op "github.com/Yui100901/matrestra/internal/modules/ops/app"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestOpsSettingsAndManualPreflight(t *testing.T) {
	r, old := singleHost(t)
	s := r.svc
	s.Lifecycle = false
	s.Protect = func(context.Context, *sql.Tx, contract.Target, string) error { return nil }
	_, manager, grant := r.operator(t, "policy", "nodes.read", "ops.read", "ops.configure")
	node := api.NodeRef{ID: "server"}
	if _, err := s.Settings(r.actor, node); !errors.Is(err, access.ErrDenied) {
		t.Fatal("operator read policy", err)
	}
	state, err := s.Settings(manager, node)
	if err != nil || state.Policy.Revision != 0 || len(state.Base) != 2 {
		t.Fatal("settings", err)
	}
	p := state.Policy
	p.Root = "/tmp/../etc"
	if _, err := s.SettingsReview(manager, p); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("directory escape", err)
	}
	p.Root = "/srv/runtime"
	p.Lifecycle = true
	p.Disabled = []string{"uptime"}
	p.Commands = []api.OpsCommandRule{{ID: "date", Description: "查看时间", Args: []string{"/bin/date"}, TimeoutSeconds: 4,
		Presets: []api.OpsPresetRule{{ID: "utc", Label: "世界时", Args: []string{"-u"}}}}}
	p.Commands[0].ID = "clock"
	if _, err := s.SettingsReview(manager, p); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("shadowing", err)
	}
	p.Commands[0].ID = "date"
	ticket, err := s.SettingsReview(manager, p)
	if err != nil {
		t.Fatal(err)
	}
	save := func(v api.OpsServerPolicy) (api.OpsSettings, error) {
		return s.SettingsApply(manager, api.OpsSettingsApply{Policy: v, Token: ticket.Token})
	}
	bad := p
	bad.Root = "/var/log"
	if _, err := save(bad); err == nil {
		t.Fatal("directory changed after review")
	}
	current, err := save(p)
	if err != nil || current.Policy.Revision != 1 {
		t.Fatal("apply settings", err)
	}
	me, err := r.s.Me(manager)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.db.View(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		for space, want := range map[string]int{me.Space.ID: 1, "other": 0} {
			if count, err := s.PolicyCount(ctx, tx, space); err != nil || count != want {
				t.Fatal("diagnostic count", space, count, err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := save(p); !errors.Is(err, access.ErrConflict) {
		t.Fatal("replay", err)
	}
	if _, err := s.HostApply(r.actor, api.OpsHostApply{Change: old}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale command", err)
	}
	view, err := s.Host(r.actor, api.OpsHostQuery{NodeID: "server", Page: 1})
	if err != nil || view.Version == old.Version || len(view.Commands) != 2 || view.Commands[1].ID != "date" || view.Commands[1].ReadOnly {
		t.Fatal("host catalog", err)
	}
	ops, err := s.List(r.actor)
	if err != nil || !ops.Lifecycle {
		t.Fatal("online lifecycle", err)
	}
	proposal, err := s.Expand(r.actor, api.OpsGroupRequest{Nodes: []string{"other", "server"}, Kind: "command", Command: "uptime"})
	if err != nil || len(proposal.Targets) != 1 || proposal.Targets[0].Node != "other" || len(proposal.Excluded) != 1 || proposal.Excluded[0].Node != "server" || proposal.Excluded[0].Reason != "command_disabled" || len(proposal.Commands) != 1 || proposal.Commands[0].ID != "clock" {
		t.Fatal("common catalog", proposal, err)
	}
	if _, err := s.Expand(r.actor, api.OpsGroupRequest{Nodes: []string{"server", "server"}, Kind: "command"}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("duplicate targets", err)
	}
	d := api.OpsDefinition{Name: "check", Kind: "command", Command: "date", Preset: "utc", Nodes: []string{"server"}, Batches: []int{1}, Threshold: 1}
	invoke := s.Invoke
	s.Invoke = func(ctx context.Context, c op.Call, g op.Guard) (api.OpsResult, error) {
		if c.Policy.Revision != 1 || c.Policy.Root != "/srv/runtime" || c.Policy.Timeout != 4 || !slices.Equal(c.Policy.Args, []string{"/bin/date", "-u"}) {
			t.Error("unreviewed invocation")
		}
		return invoke(ctx, c, g)
	}
	run := api.OpsChange{Action: "run", Definition: d}
	if got := r.cycle(t, applyOps(t, s, r.actor, run).RunID); got.Summary.Status != "success" {
		t.Fatal(got.Summary)
	}
	id := applyOps(t, s, r.actor, run).RunID
	p = current.Policy
	p.Commands = []api.OpsCommandRule{}
	ticket, err = s.SettingsReview(manager, p)
	if err != nil {
		t.Fatal(err)
	}
	current, err = save(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.cycle(t, id); len(r.calls) != 1 || got.Summary.Status == "success" {
		t.Fatal("stale policy reached host", got.Summary, r.calls)
	}
	if _, err = s.Preview(r.actor, run); err == nil {
		t.Fatal("removed command")
	}
	ticket, err = s.SettingsReview(manager, current.Policy)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.s.Withdraw(r.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	if _, err = save(current.Policy); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked admin", err)
	}
}
