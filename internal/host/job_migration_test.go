package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func sampleJob(name, recipe string) api.JobInventory {
	return api.JobInventory{Name: name, Owner: "demo-team", Recipe: recipe, Facts: []api.JobFact{
		{Area: "source", Mapping: "rebind", Note: "app main", Resolved: true},
		{Area: "tools", Mapping: "reuse", Note: "Git 2 and POSIX sh"},
		{Area: "identity", Mapping: "rebind", Note: "isolated ci", Resolved: true},
		{Area: "workspace", Mapping: "rewrite", Note: "disposable src", Resolved: true},
		{Area: "credentials", Mapping: "rebind", Note: "connection", Resolved: true},
		{Area: "locks", Mapping: "rewrite", Note: "service path", Resolved: true},
		{Area: "products", Mapping: "reuse", Note: "file app"},
		{Area: "effects", Mapping: "rewrite", Note: "isolated only", Resolved: true},
		{Area: "plugins", Mapping: "reuse", Note: "none"},
		{Area: "dependencies", Mapping: "reuse", Note: "none"},
		{Area: "triggers", Mapping: "rebind", Note: "isolated webhook", Resolved: true},
		{Area: "checks", Mapping: "reuse", Note: "file verification"},
	}}
}

func (h *deliveryLab) migrate(t *testing.T, actor context.Context, c api.MigrationChange) api.JobMigration {
	t.Helper()
	in := api.MigrationApply{Change: c}
	if c.Action != "save" && c.Action != "compare" {
		ticket, err := h.svc.ReviewMigration(actor, api.MigrationReview{Change: c})
		if err != nil {
			t.Fatal("review", c.Action, err)
		}
		in.Token = ticket.Token
		if _, err := h.svc.ApplyMigration(actor, api.MigrationApply{Change: c}); !errors.Is(err, access.ErrDenied) {
			t.Fatal("handover without confirmation", c.Action, err)
		}
	}
	v, err := h.svc.ApplyMigration(actor, in)
	if err != nil || v.Revision != c.Revision+1 {
		t.Fatal(c.Action, err, v.Revision)
	}
	return v
}
func jobCheck(v api.JobMigration, action, version, evidence string) api.MigrationChange {
	c := api.MigrationChange{MigrationRef: v.MigrationRef, Action: action}
	if action != "freeze_new" {
		c.Check = &api.HandoverCheck{Stopped: true, Drained: true, Revoked: true, Verified: true, Version: version, Evidence: evidence}
	}
	return c
}

func TestJobMigrationHistoryAndRedaction(t *testing.T) {
	h := newDelivery(t, "delivery.artifacts", "delivery.migrate")
	in := sampleJob("site-check", "BUILD_ONLY")
	c := api.MigrationChange{MigrationRef: api.MigrationRef{ProjectID: h.set.ProjectID}, Action: "save", Inventory: &in}
	invalid := func() {
		t.Helper()
		if _, err := h.svc.ReviewMigration(h.actor, api.MigrationReview{Change: c}); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("unsafe inventory", err)
		}
	}
	in.Parameters = []api.JobParameter{{Name: "API_TOKEN", Kind: "text"}}
	invalid()
	in.Parameters = nil
	for _, v := range []string{"#!/bin/sh\nmake", "cat x | sh", "password=example", "https://owner:pass@invalid.test"} {
		in.Facts[0].Note = v
		invalid()
	}
	in.Facts[0].Note = "site main"
	in.Facts[8].Mapping = "unsupported"
	in.Facts[9].Mapping = "rewrite"
	first := h.migrate(t, h.actor, c)
	if !slices.Contains(first.Blockers, "fact.plugins") || !slices.Contains(first.Blockers, "fact.dependencies") {
		t.Fatal("missing blockers", first.Blockers)
	}
	if _, err := h.svc.ReviewMigration(h.actor, api.MigrationReview{Change: c}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("duplicate", err)
	}
	c.MigrationRef = first.MigrationRef
	in.Facts[8].Mapping = "reuse"
	in.Facts[9].Resolved = true
	next := h.migrate(t, h.actor, c)
	if _, err := h.svc.ReviewMigration(h.actor, api.MigrationReview{Change: c}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale version", err)
	}
	old, err := h.svc.MigrationDetail(h.actor, first.MigrationRef)
	if err != nil || old.Inventory.Facts[8].Mapping != "unsupported" {
		t.Fatal("history", err)
	}
	list, err := h.svc.Migrations(h.actor, api.MigrationQuery{ProjectID: next.ProjectID})
	if err != nil || len(list.Items) != 1 || list.Items[0].Revision != 2 || list.CanHandover {
		t.Fatal("page", err)
	}
	_, other, _ := h.operator(t, "other", "projects.read", "delivery.read")
	if _, err = h.svc.MigrationDetail(other, first.MigrationRef); !errors.Is(err, access.ErrDenied) {
		t.Fatal("disclosed", err)
	}
	if _, err = h.svc.ReviewMigration(h.actor, api.MigrationReview{Change: jobCheck(next, "freeze_old", "rev", "ticket")}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("handover without permission", err)
	}
}

func TestJobHandoverUsesSealedRun(t *testing.T) {
	h := newTransfers(t, "test", "delivery.migrate", "delivery.handover", "engine.read", "engine.create", "engine.edit", "engine.publish", "engine.rules", "engine.run")
	g := graphService(t, h.roleLab)
	h.svc.Graph = g
	in := sampleJob("site", "BUILD_ONLY")
	in.Parameters = []api.JobParameter{{Name: "flavor", Kind: "text"}}
	v := h.migrate(t, h.actor, api.MigrationChange{MigrationRef: api.MigrationRef{ProjectID: h.set.ProjectID}, Action: "save", Inventory: &in})
	draft := api.GraphDraft{Nodes: []api.GraphNode{
		{ID: "start", Type: "engine.start", Version: 1, Sources: []string{"MANUAL", "WEBHOOK"}, Parameters: []api.GraphPort{{Name: "flavor", Kind: "text", Required: true}}},
		{ID: "end", Type: "engine.end", Version: 1},
	}, Edges: []api.GraphEdge{{From: "start", To: "end"}}}
	ref := publishGraph(t, g, h.actor, draft)
	actual := []api.GraphValue{{Name: "flavor", Value: "canary"}}
	run, err := g.Start(h.actor, api.StartGraph{GraphRef: ref, Entry: "start", Key: "sample", Inputs: actual})
	if err != nil || run.Status != "success" {
		t.Fatal(run.Status, err)
	}
	commit := strings.Repeat("1", 40)
	// Seed a local receipt for the graph run. The opt-in rehearsal builds
	// the same shape of record through an actual SSH build.
	if err = h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		var raw []byte
		if err := tx.QueryRowContext(ctx, "SELECT metadata FROM delivery_artifacts WHERE id=?", h.file.ID).Scan(&raw); err != nil {
			return err
		}
		var a api.Artifact
		if err := json.Unmarshal(raw, &a); err != nil {
			return err
		}
		a.Pins = []api.RepoPin{{Alias: "app", Commit: commit}}
		a.RunID, a.GraphID, a.Version, a.InputDigest = run.ID, run.GraphID, run.Version, run.InputDigest
		raw, err := json.Marshal(a)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE delivery_artifacts SET metadata=? WHERE id=?", raw, a.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	c := api.JobComparison{ArtifactID: h.file.ID, Commit: strings.Repeat("2", 40), Alias: "app", JenkinsBuild: 1, Report: "differences", Digest: strings.Repeat("0", 64), Parameters: []api.GraphValue{{Name: "flavor", Value: "stable"}}}
	compare := func() {
		v = h.migrate(t, h.actor, api.MigrationChange{MigrationRef: v.MigrationRef, Action: "compare", Comparison: &c})
	}
	denied := func(change api.MigrationChange) {
		t.Helper()
		if _, err := h.svc.ReviewMigration(h.actor, api.MigrationReview{Change: change}); err == nil {
			t.Fatal("unexpected transition", v.State, change.Action)
		}
	}
	compare()
	if v.State != "blocked" || !slices.Equal(v.Blockers, []string{"commit", "parameters", "content", "tests", "business"}) {
		t.Fatal("bad comparison", v.Blockers)
	}
	denied(jobCheck(v, "freeze_old", commit, "queue empty"))
	c.Commit, c.Digest, c.TestsPassed, c.BusinessPassed, c.Parameters, c.Report = commit, gitstore.Digest([]byte("abc")), true, true, actual, "same bytes"
	compare()
	if v.State != "ready" || len(v.Blockers) != 0 {
		t.Fatal("comparison", v.Blockers)
	}
	// Replacing inventory removes both the comparison and its witness.
	replace := api.MigrationChange{MigrationRef: v.MigrationRef, Action: "save", Inventory: &in}
	if _, err = h.svc.ApplyMigration(h.actor, api.MigrationApply{Change: replace}); err == nil {
		t.Fatal("cleared evidence without confirmation")
	}
	ticket, err := h.svc.ReviewMigration(h.actor, api.MigrationReview{Change: replace})
	if err != nil {
		t.Fatal(err)
	}
	v, err = h.svc.ApplyMigration(h.actor, api.MigrationApply{Change: replace, Token: ticket.Token})
	if err != nil || v.Comparison != nil || v.Witness != nil || v.State == "ready" {
		t.Fatal("retained invalid evidence", v.State, err)
	}
	denied(jobCheck(v, "freeze_old", commit, "cleared"))
	compare()
	denied(jobCheck(v, "enable_new", commit, "bypass"))
	rules := &ruleLab{roleLab: h.roleLab, svc: g, operatorCtx: h.actor}
	rule := rules.enable(t, api.RuleSpec{GraphID: ref.ID, Version: ref.Version, Entry: "start", Source: "WEBHOOK", Issuer: "isolated", MaxAgeSeconds: 120, Inputs: actual})
	denied(jobCheck(v, "freeze_old", commit, "rule still enabled"))
	rules.change(t, api.RuleChange{Action: "disable", RuleRef: rule.RuleRef})
	incomplete := jobCheck(v, "freeze_old", commit, "not drained")
	incomplete.Check.Drained = false
	denied(incomplete)
	for i, action := range []string{"freeze_old", "enable_new", "freeze_new", "restore_old", "finish"} {
		change := jobCheck(v, action, commit, "isolated")
		v = h.migrate(t, h.actor, change)
		denied(change)
		if i == 1 {
			denied(jobCheck(v, "restore_old", commit, "bypass"))
		}
		var count, active int
		if err = h.db.Read().QueryRowContext(t.Context(), "SELECT count(*),coalesce(sum(enabled),0) FROM delivery_handover WHERE migration_id=?", v.ID).Scan(&count, &active); err != nil {
			t.Fatal(err)
		}
		if (count == 0) != (action == "finish") || (active == 1) != (action == "enable_new") {
			t.Fatal(action, count, active)
		}
	}
	latest, err := h.svc.MigrationDetail(h.actor, api.MigrationRef{ProjectID: v.ProjectID, ID: v.ID})
	if err != nil || latest.State != "finished" || len(latest.History) != 10 || latest.History[0].Revision != 10 {
		t.Fatal(err, latest.State, latest.History)
	}
}

func TestJobFreezeBlocksAliasAndLateReservation(t *testing.T) {
	h := newTransfers(t, "test")
	v, err := h.svc.PreviewDeploy(h.actor, h.input())
	if err != nil {
		t.Fatal(err)
	}
	ref := api.DeployRef{ProjectID: v.Input.ProjectID, ID: v.ID}
	proof, err := h.svc.ReviewDeploy(h.actor, api.DeployReview{Ref: ref})
	if err != nil {
		t.Fatal(err)
	}
	if err = h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO delivery_handover(resource,space_id,project_id,migration_id,graph_id,version,enabled) VALUES(?,?,?,?,?,?,0)", "target."+domain.Physical(h.target), "other", "project", "migration", "graph", 1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = h.svc.PreviewDeploy(h.actor, h.input()); !errors.Is(err, access.ErrDenied) {
		t.Fatal("alias", err)
	}
	if _, err = h.svc.ApplyDeploy(h.actor, api.DeployApply{Ref: ref, Token: proof.Token}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("late reservation", err)
	}
	h.worker.Cycle(t.Context())
	if h.sends != 0 {
		t.Fatal("write while frozen")
	}
}
