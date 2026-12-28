package host

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	nodeshttp "github.com/Yui100901/matrestra/internal/modules/nodes/http"
	opshttp "github.com/Yui100901/matrestra/internal/modules/ops/http"
)

// The catalogue, frozen group, run, worker and authorization are local and
// live. Only the SSH adapter is replaced by the fixture.
func TestOpsWorkflowConsole(t *testing.T) {
	tag := os.Getenv("MATRESTRA_TEST_OPS_WEB")
	if tag == "" {
		t.Skip("requires a built console, Node and Chrome")
	}
	if tag != "ops" && tag != "complete" {
		t.Fatal("unexpected assembly")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 110*time.Second)
	defer cancel()
	h := groupedOps(t, 4)
	d := h.definition()
	h.fail, h.unknown = d.Nodes[1], d.Nodes[2]
	id := applyOps(t, h.svc, h.actor, api.OpsChange{Action: "run", Definition: d}).RunID
	h.cycle(t, id)
	before := h.cycle(t, id)
	if before.Summary.Unconfirmed != 1 || before.Summary.Failed != 1 || len(h.calls) != 3 {
		t.Fatal("mixed fixture", before.Summary)
	}
	r := router(func() bool { return true })
	mountIdentity(ctx, r, h.s, h.Manager, nil)
	apiRoot := r.With(iamhttp.Protect(h.s))
	nodeshttp.Mount(apiRoot, h.inventory)
	opshttp.Mount(apiRoot, h.svc)
	dir := filepath.Join("..", "..", "web")
	assets := os.Getenv("MATRESTRA_TEST_OPS_ASSETS")
	if assets == "" {
		assets = filepath.Join(dir, "dist-"+tag)
	}
	root, err := mountConsole(r, assets)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	srv := httptest.NewServer(r)
	defer srv.Close()
	cmd := exec.CommandContext(ctx, "node", "tests/ops-workflow.mjs")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TEST_OPS_URL="+srv.URL, "TEST_OPS_LOGIN="+operatorProof().Password, "TEST_OPS_RUN="+id)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("console %s: %v\n%s", tag, err, data)
	}
	after := h.cycle(t, id)
	if after.Summary != before.Summary || len(h.calls) != 3 {
		t.Fatal("unexpected dispatch", after.Summary)
	}
	// Produce both a skipped tick and a real run. Replace its only target
	// before revoking that target, leaving the revised plan visible.
	h.fail, h.unknown = "", ""
	h.now = h.now.Truncate(time.Minute).Add(time.Minute)
	d = api.OpsDefinition{Name: "旧范围定时方案", Kind: "command", Command: "uptime", Threshold: 1,
		Nodes: h.servers[:1], Batches: []int{1}, Cron: "* * * * *", Zone: "UTC", Missed: "skip"}
	applyOps(t, h.svc, h.actor, api.OpsChange{Action: "save", Definition: d})
	h.worker.Cycle(t.Context())
	h.now = h.now.Add(2 * time.Minute)
	h.advanceSchedule(t)
	list := h.advanceSchedule(t)
	if len(list.Ticks) != 2 || list.Ticks[0].RunID == "" || list.Ticks[1].Status != "missed" {
		t.Fatal("missing old ticks", list.Ticks)
	}
	d = h.plan(t)
	d.Name, d.Nodes = "换版后的方案", h.servers[1:2]
	applyOps(t, h.svc, h.actor, api.OpsChange{Action: "save", Definition: d})
	rule := comparisonRule(t, h)
	one := api.OpsDefinition{Name: "原始名单任务", Kind: "command", Command: "uptime", Nodes: h.servers[:1], Batches: []int{1}, Threshold: 1}
	run := applyOps(t, h.svc, h.actor, api.OpsChange{Action: "run", Definition: one, SavedTarget: &rule.OpsRef})
	h.cycle(t, run.RunID)
	markOpsServer(t, h, h.servers[0], "east")
	markOpsServer(t, h, h.servers[1], "east", "web")
	check := func(stage string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, "node", "tests/ops-ticks.mjs")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "TEST_OPS_URL="+srv.URL, "TEST_OPS_LOGIN="+operatorProof().Password,
			"TEST_OPS_RUN="+list.Ticks[0].RunID, "TEST_OPS_PLAN="+d.ID, "TEST_OPS_PHASE="+stage)
		if data, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("console %s %s: %v\n%s", tag, stage, err, data)
		}
	}
	check("visible")
	me, err := h.s.Me(h.actor)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(h.binding)); err != nil {
		t.Fatal(err)
	}
	h.bind(t, me.Member, h.create(t, "new-scope", "ops.read", "nodes.read"), nodes.Scope(api.Node{ID: d.Nodes[0], Kind: "server"}))
	check("restricted")
}
