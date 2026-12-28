package host

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestOpsTaskVisibilityAndPagination(t *testing.T) {
	r := operations(t)
	_, r.actor, r.binding = r.operator(t, "task-owner", "nodes.read", "ops.read", "ops.command", "ops.file_read", "ops.schedule", "ssh.read", "ssh.use")
	pause := r.pauseSchedule(t)
	r.fillRecentHistory(t)
	first, err := r.svc.Tasks(r.actor, api.TaskQuery{})
	if err != nil || len(first.Items) != 30 || !first.More {
		t.Fatal(len(first.Items), err)
	}
	raw, _ := json.Marshal(first)
	for _, hidden := range []string{"app.conf", "credential", "token=", "uptime", "Output", "stdout", "host-"} {
		if strings.Contains(string(raw), hidden) {
			t.Fatal("non-summary data", hidden)
		}
	}
	seen := map[string]bool{}
	for page := first; ; {
		for _, item := range page.Items {
			if seen[item.ID] || item.ID == "" || item.UpdatedAt < item.StartedAt {
				t.Fatal("unstable cursor", item)
			}
			seen[item.ID] = true
		}
		if !page.More {
			break
		}
		last := page.Items[len(page.Items)-1]
		page, err = r.svc.Tasks(r.actor, api.TaskQuery{Before: last.UpdatedAt, ID: last.ID})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != 101 || !seen[pause.Run.ID] {
		t.Fatal("missing old task", len(seen))
	}
	pending, err := r.svc.Tasks(r.actor, api.TaskQuery{State: "pending"})
	if err != nil || pending.More || len(pending.Items) != 1 || pending.Items[0].ID != pause.Run.ID || pending.Items[0].Status != "paused" {
		t.Fatal("filter", pending, err)
	}
	for _, q := range []api.TaskQuery{{State: "unexpected"}, {ID: "a"}, {Before: 10}} {
		if _, err := r.svc.Tasks(r.actor, q); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("bad query", q, err)
		}
	}
	_, peer, _ := r.operator(t, "task-peer", "nodes.read", "ops.read", "ops.file_read")
	if page, err := r.svc.Tasks(peer, api.TaskQuery{}); err != nil || len(page.Items) != 0 || page.More {
		t.Fatal("other member", page, err)
	}
	me, err := r.s.Me(r.actor)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.s.Withdraw(r.admin, withdraw(r.binding)); err != nil {
		t.Fatal(err)
	}
	r.bind(t, me.Member, r.create(t, "still-ops", "ops.read"), domain.Whole)
	r.bind(t, me.Member, r.create(t, "read-some-nodes", "nodes.read"), nodes.Scope(api.Node{ID: "another", Kind: "server"}))
	if page, err := r.svc.Tasks(r.actor, api.TaskQuery{}); err != nil || len(page.Items) != 0 || page.More {
		t.Fatal("revoked file or partial batch", page, err)
	}
}

func TestOpsTaskDirectCommand(t *testing.T) {
	r, cmd := singleHost(t)
	receipt, err := r.svc.HostApply(r.actor, api.OpsHostApply{Change: cmd})
	if err != nil {
		t.Fatal(err)
	}
	if page, err := r.svc.Tasks(r.actor, api.TaskQuery{State: "running"}); err != nil || len(page.Items) != 1 || page.Items[0].ID != receipt.RunID || len(r.calls) != 0 {
		t.Fatal("listing advanced the command", page, err)
	}
	r.fail = cmd.Target.NodeID
	r.cycle(t, receipt.RunID)
	if page, err := r.svc.Tasks(r.actor, api.TaskQuery{State: "failed"}); err != nil || len(page.Items) != 1 || page.Items[0].Status != "failed" || !slices.Equal(r.calls, []string{cmd.Target.NodeID}) {
		t.Fatal("failed host command", page, err)
	}
	me, err := r.s.Me(r.actor)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.s.Withdraw(r.admin, withdraw(r.binding)); err != nil {
		t.Fatal(err)
	}
	r.bind(t, me.Member, r.create(t, "no-ssh", "ops.read", "nodes.read"), domain.Whole)
	if page, err := r.svc.Tasks(r.actor, api.TaskQuery{}); err != nil || page.More || len(page.Items) != 0 {
		t.Fatal("withdrawn SSH grant", page, err)
	}
}
