package host

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	op "github.com/Yui100901/matrestra/internal/modules/ops/app"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain/constraints"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// This adapter executes no commands and never connects to a server. The
// actual Linux executor separately checks the same versions under a lock.
type fileLab struct {
	*opsLab
	bodies   map[string]string
	failures map[string]string
	commands []string
}

func fileOperations(t *testing.T) *fileLab {
	t.Helper()
	lab := &fileLab{opsLab: operations(t), bodies: map[string]string{}, failures: map[string]string{}}
	lab.svc.Invoke = func(ctx context.Context, c op.Call, guard op.Guard) (api.OpsResult, error) {
		if err := lab.db.Write(ctx, guard); err != nil {
			return api.OpsResult{}, err
		}
		lab.mu.Lock()
		defer lab.mu.Unlock()
		d, id := c.Definition, c.Target.Binding.NodeID
		body := lab.bodies[id]
		cur := constraints.FileDigest(body)
		v := api.OpsResult{Status: "success", Before: cur, After: cur}
		if d.Kind == "read" {
			if !c.Check {
				v.Output = body
			}
			return v, nil
		}
		if d.Kind == "command" {
			if c.ReloadPath != "app/config" || c.Before != cur {
				return api.OpsResult{Status: "blocked", Exit: -1}, nil
			}
			if !c.Check {
				lab.commands = append(lab.commands, id)
			}
			return v, nil
		}
		v.Changed = body != d.Content
		if c.Check {
			return v, nil
		} // The controller must independently enforce pins.
		if c.Before != cur {
			return api.OpsResult{Status: "blocked", Exit: -1}, nil
		}
		switch lab.failures[id] {
		case "conflict":
			lab.bodies[id] = "another writer"
			return api.OpsResult{Status: "blocked", Exit: -1}, nil
		case "failed":
			return api.OpsResult{Status: "failed", Exit: 75, Retryable: true}, nil
		case "timeout":
			return api.OpsResult{Status: "timeout", Exit: -1}, nil
		case "unconfirmed":
			return api.OpsResult{}, context.DeadlineExceeded
		case "mismatch":
			v.After = constraints.FileDigest("wrong bytes")
			return v, nil
		}
		lab.bodies[id] = d.Content
		v.After = constraints.FileDigest(d.Content)
		v.Backup = v.Changed
		return v, nil
	}
	return lab
}

func fileWrite(ids ...string) api.OpsDefinition {
	return api.OpsDefinition{Name: "config", Kind: "write", Path: "app/config", Content: "[app]\nport=1234", Validation: "INI", Nodes: ids, Batches: []int{len(ids)}, Threshold: 1}
}
func followFile(d api.OpsDetail, mode string, ids ...string) api.OpsChange {
	v := fileWrite(ids...)
	if mode == "reload" {
		v.Kind, v.Content, v.Validation, v.Path, v.Command = "command", "", "", "", "uptime"
	}
	return api.OpsChange{Action: "run", Definition: v, FileSource: &api.OpsFileSource{Mode: mode, Run: d.Summary.OpsRef, Path: d.Definition.Path}}
}

func TestOpsFilePreviewRechecksComparedVersionsAndReference(t *testing.T) {
	r := fileOperations(t)
	d := fileWrite("reference", "one", "two")
	r.bodies["reference"], r.bodies["one"], r.bodies["two"] = d.Content, "first", "second"
	for _, bad := range []struct{ format, content string }{{"INI", "port=1\nport:2"}, {"JSON", "{"}, {"other", "{}"}, {"", "ab\x00c"}} {
		altered := d
		altered.Validation, altered.Content = bad.format, bad.content
		if _, err := r.svc.Preview(r.actor, api.OpsChange{Action: "run", Definition: altered}); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("accepted invalid syntax", err)
		}
	}
	d.Kind, d.Content, d.Validation = "read", "", ""
	read := r.cycle(t, applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: d}).RunID)
	compare := followFile(read, "compare", "one", "two")
	compare.FileSource.Reference = "reference"
	p := r.preview(t, compare)
	if !p.RequiresConfirmation || p.FileSource == nil || *p.FileSource != *compare.FileSource || len(p.Targets) != 2 || p.Targets[0].Before == p.Targets[1].Before ||
		p.Targets[0].SourceDigest != read.Results[1].After || p.Targets[1].SourceDigest != read.Results[2].After {
		t.Fatal("unbound targets", p.Targets)
	}
	for _, alter := range []func(*api.OpsChange){
		func(ch *api.OpsChange) { ch.Action = "save" },
		func(ch *api.OpsChange) { ch.Definition.SnapshotID = "group" },
		func(ch *api.OpsChange) {
			ch.Definition.Cron, ch.Definition.Zone, ch.Definition.Missed = "0 1 * * *", "UTC", "skip"
		},
		func(ch *api.OpsChange) { ch.Definition.Path = "other" },
		func(ch *api.OpsChange) { ch.Definition.Content = "port=9876" },
		func(ch *api.OpsChange) { ch.FileSource.Reference = "outside" },
		func(ch *api.OpsChange) { ch.FileSource.Run.Revision++ },
		func(ch *api.OpsChange) { ch.FileSource.Mode = "retry" },
		func(ch *api.OpsChange) { ch.Definition.Nodes = []string{"one", "outside"} },
	} {
		bad := compare
		src := *compare.FileSource
		bad.FileSource = &src
		alter(&bad)
		if _, err := r.svc.Preview(r.actor, bad); err == nil {
			t.Fatal("accepted altered source")
		}
	}
	_, other, _ := r.operator(t, "other", "ops.read", "ops.file_read", "ops.file_write", "ssh.read", "ssh.use")
	if _, err := r.svc.Preview(other, compare); !errors.Is(err, access.ErrDenied) {
		t.Fatal("another actor", err)
	}
	r.bodies["one"] = "changed"
	if _, err := r.svc.Preview(r.actor, compare); !errors.Is(err, access.ErrConflict) {
		t.Fatal("accepted stale per-host digest", err)
	}
	r.bodies["one"] = "first"
	r.version++
	if _, err := r.svc.Review(r.actor, api.OpsReview{ID: p.ID}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("credential changed", err)
	}
	r.version--
	receipt := applyOps(t, r.svc, r.actor, compare)
	r.bodies["two"] = "after review"
	out := r.cycle(t, receipt.RunID)
	if out.FileSource == nil || *out.FileSource != *compare.FileSource || out.Results[0].Status != "success" || out.Results[1].Status != "blocked" || r.bodies["two"] != "after review" || len(r.commands) != 0 {
		t.Fatal("compare changed an unapproved file or ran a command", out.Results)
	}
}

func TestOpsFileResolveAndResumePreserveFrozenComparison(t *testing.T) {
	r := fileOperations(t)
	d := fileWrite("one", "two")
	d.Kind, d.Content, d.Validation = "read", "", ""
	read := r.cycle(t, applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: d}).RunID)
	compare := followFile(read, "compare", "one", "two")
	compare.Definition.Batches = []int{1, 1}
	r.failures["one"] = "unconfirmed"
	out := r.cycle(t, applyOps(t, r.svc, r.actor, compare).RunID)
	if out.Summary.Unconfirmed != 1 || out.Summary.Pending != 1 || out.FileActions[1].Reason != "pending" {
		t.Fatal(out.Summary, out.FileActions)
	}
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "resolve", Run: out.Summary.OpsRef, Node: "one", Outcome: "failed", Evidence: "ticket-123"})
	paused, err := r.svc.Detail(r.actor, out.Summary.OpsRef)
	if err != nil || paused.Summary.Status != "paused" {
		t.Fatal(paused.Summary, err)
	}
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "resume", Run: paused.Summary.OpsRef})
	done := r.cycle(t, out.Summary.ID)
	if len(done.Results) != 2 || done.Results[0].Attempt != 1 || done.Results[1].Status != "success" || r.bodies["two"] != compare.Definition.Content || done.FileSource == nil || done.FileSource.Run != read.Summary.OpsRef {
		t.Fatal("lost comparison pins during resume", done.Results)
	}
}

func TestOpsFileOldSourceHiddenWhenOneOriginalTargetLeavesScope(t *testing.T) {
	r := fileOperations(t)
	d := fileWrite("one", "other")
	d.Kind, d.Content, d.Validation = "read", "", ""
	read := r.cycle(t, applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: d}).RunID)
	compare := followFile(read, "compare", "one")
	out := r.cycle(t, applyOps(t, r.svc, r.actor, compare).RunID)
	if out.FileSource == nil {
		t.Fatal("missing readable source")
	}
	me, err := r.s.Me(r.actor)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.s.Withdraw(r.admin, withdraw(r.binding)); err != nil {
		t.Fatal(err)
	}
	role := r.create(t, "one-file-server", "ops.read", "ops.file_read", "ops.file_write", "ssh.read", "ssh.use")
	r.bind(t, me.Member, role, nodes.Scope(api.Node{ID: "one", Kind: "server"}))
	visible, err := r.svc.Detail(r.actor, out.Summary.OpsRef)
	if err != nil || visible.FileSource != nil || len(visible.Results) != 1 {
		t.Fatal("leaked source link", err)
	}
	if _, err := r.svc.Preview(r.actor, compare); !errors.Is(err, access.ErrDenied) {
		t.Fatal("accepted inaccessible original run", err)
	}
}

func TestOpsFileFollowupRechecksOnlyDefiniteFailuresAndReloadsOnlyWrittenFiles(t *testing.T) {
	r := fileOperations(t)
	write := fileWrite("ok", "conflict", "failed", "unknown", "same", "mismatch", "timeout")
	r.bodies["same"] = write.Content
	r.failures = map[string]string{"conflict": "conflict", "failed": "failed", "unknown": "unconfirmed", "mismatch": "mismatch", "timeout": "timeout"}
	detail := r.cycle(t, applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: write}).RunID)
	if detail.Summary.Status != "review" || detail.Summary.Unconfirmed != 2 || len(detail.FileActions) != 7 || len(r.commands) > 0 {
		t.Fatal(detail.Summary, detail.FileActions)
	}
	for i, want := range []string{"reload", "retry", "retry", "unknown", "unchanged", "unknown", "unknown"} {
		v := detail.FileActions[i]
		if v.Node != write.Nodes[i] || v.Mode+v.Reason != want || detail.Results[i].Retryable {
			t.Fatalf("target %d %v %v", i, v, detail.Results[i])
		}
		for _, mode := range []string{"reload", "retry"} {
			if mode == want {
				continue
			}
			if _, err := r.svc.Preview(r.actor, followFile(detail, mode, v.Node)); err == nil {
				t.Fatal("ineligible target", v.Node, mode)
			}
		}
	}
	if _, err := r.svc.Preview(r.actor, api.OpsChange{Action: "retry", Run: detail.Summary.OpsRef}); err == nil {
		t.Fatal("generic retry")
	}
	for _, mutate := range []func(*api.OpsDefinition){
		func(d *api.OpsDefinition) { d.Content = "port=1" },
		func(d *api.OpsDefinition) { d.Validation = "" },
		func(d *api.OpsDefinition) { d.Baseline = constraints.FileDigest("another writer") },
	} {
		bad := followFile(detail, "retry", "conflict")
		mutate(&bad.Definition)
		if _, err := r.svc.Preview(r.actor, bad); err == nil {
			t.Fatal("accepted modified retry")
		}
	}
	reload := followFile(detail, "reload", "ok")
	pre := r.preview(t, reload)
	if !pre.RequiresConfirmation || pre.Targets[0].Before != detail.Results[0].After || len(r.commands) != 0 {
		t.Fatal("reload preflight")
	}
	if _, err := r.svc.Apply(r.actor, api.OpsApply{ID: pre.ID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("automatic reload accepted", err)
	}
	r.bodies["ok"] = "edited again"
	if _, err := r.svc.Preview(r.actor, reload); !errors.Is(err, access.ErrConflict) {
		t.Fatal("accepted file drift", err)
	}
	r.bodies["ok"] = write.Content
	dispatch := applyOps(t, r.svc, r.actor, reload)
	if len(r.commands) != 0 {
		t.Fatal("ran before dispatch")
	}
	r.bodies["ok"] = "edited after approval"
	if out := r.cycle(t, dispatch.RunID); out.Results[0].Status != "blocked" || len(r.commands) != 0 {
		t.Fatal("stale reload", out.Results)
	}
	r.bodies["ok"] = write.Content
	if out := r.cycle(t, applyOps(t, r.svc, r.actor, reload).RunID); out.Results[0].Status != "success" || !slices.Equal(r.commands, []string{"ok"}) {
		t.Fatal("manual reload", out.Results)
	}
	retry := followFile(detail, "retry", "conflict")
	p := r.preview(t, retry)
	if !p.RequiresConfirmation || len(p.Targets) != 1 || p.Targets[0].SourceDigest != detail.Results[1].Before ||
		p.Targets[0].Before != constraints.FileDigest("another writer") || p.Targets[0].Before == p.Targets[0].SourceDigest {
		t.Fatal("conflict not refreshed", p.Targets)
	}
	delete(r.failures, "conflict")
	out := r.cycle(t, applyOps(t, r.svc, r.actor, retry).RunID)
	if len(out.Results) != 1 || out.Results[0].Node != "conflict" || out.Results[0].Status != "success" || r.bodies["failed"] != "" || len(r.commands) != 1 {
		t.Fatal("unexpected retry targets", out.Results)
	}
	// Reconciliation changes the original revision. Neither a stale preview
	// nor a manually resolved failure may be used to issue a second write.
	stale := r.preview(t, followFile(detail, "retry", "failed"))
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "resolve", Run: detail.Summary.OpsRef, Node: "unknown", Outcome: "failed", Evidence: "human"})
	if _, err := r.svc.Review(r.actor, api.OpsReview{ID: stale.ID}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("accepted superseded preview", err)
	}
	latest, err := r.svc.Detail(r.actor, detail.Summary.OpsRef)
	if err != nil || latest.FileActions[3].Reason != "reconciled" {
		t.Fatal("reconciled receipt", latest.FileActions, err)
	}
	if _, err := r.svc.Preview(r.actor, followFile(latest, "retry", "unknown")); err == nil {
		t.Fatal("replayed unknown after reconciliation")
	}
}

func TestOpsFileReloadChecksIdentityAndOriginalWriteGrant(t *testing.T) {
	r := fileOperations(t)
	detail := r.cycle(t, applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: fileWrite("one")}).RunID)
	reload := followFile(detail, "reload", "one")
	r.version++
	if p, err := r.svc.Detail(r.actor, detail.Summary.OpsRef); err != nil || p.FileActions[0].Reason != "identity" {
		t.Fatal(p.FileActions, err)
	}
	if _, err := r.svc.Preview(r.actor, reload); !errors.Is(err, access.ErrConflict) {
		t.Fatal("changed SSH identity", err)
	}
	r.version--
	me, err := r.s.Me(r.actor)
	if err != nil {
		t.Fatal(err)
	}
	r.bind(t, me.Member, r.create(t, "reload-only", "ops.read", "ops.command", "ssh.read", "ssh.use"), domain.Whole)
	p := r.preview(t, reload)
	id := applyOps(t, r.svc, r.actor, reload).RunID
	if err := r.s.Withdraw(r.admin, withdraw(r.binding)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Review(r.actor, api.OpsReview{ID: p.ID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("lost write grant", err)
	}
	if v, err := r.svc.Detail(r.actor, detail.Summary.OpsRef); err != nil || v.FileActions[0].Reason != "permission" {
		t.Fatal(v.FileActions, err)
	}
	out := r.cycle(t, id)
	if len(r.commands) != 0 || out.Summary.Status != "blocked" {
		t.Fatal("dispatched after revocation", out.Summary)
	}
}
