package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestRecoverySnapshotNodeGroups(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle)
	s := nodeService(h)
	_, owner, _ := h.operator(t, "planner", "nodes.types", "nodes.create", "nodes.define", "nodes.read", "nodes.manage", "nodes.groups")
	_, reviewer, grant := h.operator(t, "reviewer", "nodes.read", "nodes.approve")
	group := func(name, risk string) (api.NodeGroup, api.Node) {
		t.Helper()
		def := sampleType(name)
		def.Schema.Actions[0].Risk = risk
		ty, err := s.Publish(owner, api.PublishNodeType{Definition: def})
		if err != nil {
			t.Fatal(err)
		}
		n := addNode(t, s, owner, ty, name)
		return saveGroup(t, s, owner, api.NodeGroup{Name: name, Members: []api.NodePlacement{{ID: n.ID, Revision: n.Revision}}}), n
	}
	freeze := func(g api.NodeGroup) string {
		t.Helper()
		snap, err := s.Freeze(owner, g)
		if err != nil {
			t.Fatal(err)
		}
		return snap.ID
	}
	// Exercise the normal submission, delayed dispatch and scheduled-plan
	// paths. A failed login or module admission must not count as a denial.
	check := func(id string, n api.Node, want error) {
		t.Helper()
		if _, err := s.Validate(owner, api.FreezeRef{ID: id}); !errors.Is(err, want) {
			t.Error("validate", err, "want", want)
		}
		if err := s.Run(owner, "nodes.groups.validate", "nodes.groups", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
			if _, _, err := s.PreflightTargets(ctx, tx, a, id); !errors.Is(err, want) {
				t.Error("preflight", err, "want", want)
			}
			if _, err := s.HeldTarget(ctx, tx, a, id, n); !errors.Is(err, want) {
				t.Error("delayed dispatch", err, "want", want)
			}
			if err := s.CheckFrozen(ctx, tx, a, id); !errors.Is(err, want) {
				t.Error("scheduled plan", err, "want", want)
			}
			return nil
		}); err != nil {
			t.Fatal("snapshot check admission", err)
		}
	}

	high, target := group("开关", "high")
	low, lamp := group("照明", "normal")
	approved, pending, normal := freeze(high), freeze(high), freeze(low)
	approveTargets(t, s, reviewer, approved)

	h.reopen()
	attachRecovered(t, h, h.lab)
	s = nodeService(h)
	check(approved, target, nil)
	check(normal, lamp, nil)
	checkReview(t, s.FreezeReviews, reviewer, pending, "freeze", true, false)

	// Both changes are missing from the historical copy. Reauthenticating
	// with the restored accounts must not bring either decision back.
	restore := recoverySnapshot(t, h.lab)
	approveTargets(t, s, reviewer, pending)
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	check(approved, target, access.ErrDenied)
	r := restore()
	history := func(wantCancelled int) {
		t.Helper()
		var total, cancelled, reviewed int
		err := r.db.Read().QueryRowContext(t.Context(), `SELECT count(*),count(cancelled_at),
 count(CASE WHEN id=? AND approved_at IS NOT NULL THEN reviewer END) FROM node_snapshots`, approved).Scan(&total, &cancelled, &reviewed)
		if err != nil || total != 3 || cancelled != wantCancelled || reviewed != 1 {
			t.Error("snapshot history", total, cancelled, reviewed, err)
		}
	}
	history(0)
	recoveryDDL(t, r, `CREATE TRIGGER fail_resume BEFORE INSERT ON audit_records WHEN NEW.action='reconcile.resume'
 BEGIN SELECT RAISE(ABORT,'resume interrupted'); END`)
	report, err := r.bus.Report(t.Context())
	if err != nil || r.bus.Resume(t.Context(), report.Instance) == nil {
		t.Fatal("expected resume rollback", err)
	}
	history(0)
	recoveryDDL(t, r, "DROP TRIGGER fail_resume")
	resumeRecovered(t, r)
	history(3)
	attachRecovered(t, h, r)
	s = nodeService(h)
	owner = mustLogin(t, h.s, "east", "planner", operatorProof().Password)
	reviewer = mustLogin(t, h.s, "east", "reviewer", operatorProof().Password)
	check(approved, target, access.ErrDenied)
	check(normal, lamp, access.ErrDenied)
	if _, err := s.ApprovalReview(reviewer, api.FreezeReview{ID: pending, Proof: operatorProof()}); !errors.Is(err, access.ErrDenied) {
		t.Error("restored pending request actionable", err)
	}
	if list, err := s.Snapshots(owner, api.NodeRef{ID: high.ID}); err != nil || len(list) != 0 {
		t.Error("restored requests still active", len(list), err)
	}
	checkReview(t, s.FreezeReviews, reviewer, "", "", false, false)

	fresh := freeze(high)
	check(fresh, target, access.ErrDenied)
	approveTargets(t, s, reviewer, fresh)
	check(fresh, target, nil)
	check(approved, target, access.ErrDenied)
	check(freeze(low), lamp, nil)
}

func TestRecoverySnapshotRetainedNodeGroups(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle)
	s := nodeService(h)
	_, owner, _ := h.operator(t, "planner", "nodes.types", "nodes.create", "nodes.define", "nodes.read", "nodes.manage", "nodes.groups")
	_, reviewer, _ := h.operator(t, "reviewer", "nodes.read", "nodes.approve")
	n := addNode(t, s, owner, nodeType(t, s, owner, "开关"), "灯")
	g := saveGroup(t, s, owner, api.NodeGroup{Name: "照明", Members: []api.NodePlacement{{ID: n.ID, Revision: n.Revision}}})
	snap, err := s.Freeze(owner, g)
	if err != nil {
		t.Fatal(err)
	}
	approveTargets(t, s, reviewer, snap.ID)
	ref := api.FreezeRef{ID: snap.ID}
	h.activate(t, "nodes", false)
	h.activate(t, "nodes", true)
	if _, err := s.Validate(owner, ref); err != nil {
		t.Fatal("ordinary restart invalidated approval", err)
	}
	h.activate(t, "nodes", false)
	ctx := t.Context()
	if err := h.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return h.db.ArchiveSchema(ctx, tx, nodes.Bundle)
	}); err != nil {
		t.Fatal(err)
	}

	// Directory has no nodes code. The archive is eligible for backup but
	// the restored copy cannot run the nodes hook when leaving isolation.
	inventory := h.bundles
	h.bundles = inventory[:len(inventory)-1]
	r := recoverySnapshot(t, h.lab)()
	resumeRecovered(t, r)
	r.bundles = inventory
	restart := func() {
		t.Helper()
		r.reopen()
		if err := r.db.Migrate(ctx, recoverySchemas(t, inventory)); err != nil {
			t.Fatal(err)
		}
		attachRecovered(t, h, r)
		if err := h.Recover(ctx); err != nil {
			t.Fatal(err)
		}
		s = nodeService(h)
	}
	restart()
	h.admin = mustLogin(t, h.s, "east", "admin", testSecret)
	plan, err := h.Preview(h.admin, "nodes", true)
	if err != nil || plan.Token == "" {
		t.Fatal("enable preview", err)
	}
	// A failure at the final audit write must also undo cancellation, the
	// state transition and token consumption. Retry the same reviewed plan.
	recoveryDDL(t, r, `CREATE TRIGGER fail_reinstall BEFORE INSERT ON audit_records WHEN NEW.action='module.enabled' AND NEW.target='nodes'
 BEGIN SELECT RAISE(ABORT,'enable interrupted'); END`)
	if _, err := h.Apply(h.admin, plan.Token); err == nil {
		t.Fatal("expected enable rollback")
	}
	var count int
	if err := r.db.Read().QueryRowContext(ctx, `SELECT count(*) FROM node_snapshots WHERE id=? AND cancelled_at IS NULL`, snap.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal("partial cancellation", err)
	}
	recoveryDDL(t, r, "DROP TRIGGER fail_reinstall")
	if _, err := h.Apply(h.admin, plan.Token); err != nil {
		t.Fatal("retry enable", err)
	}
	owner = mustLogin(t, h.s, "east", "planner", operatorProof().Password)
	if _, err := s.Validate(owner, ref); !errors.Is(err, access.ErrDenied) {
		t.Error("approval revived after reinstall", err)
	}
	fresh, err := s.Freeze(owner, g)
	if err != nil {
		t.Fatal("group unavailable after reinstall", err)
	}
	reviewer = mustLogin(t, h.s, "east", "reviewer", operatorProof().Password)
	approveTargets(t, s, reviewer, fresh.ID)
	h.activate(t, "nodes", false)
	h.activate(t, "nodes", true)
	restart()
	if _, err := s.Validate(owner, api.FreezeRef{ID: fresh.ID}); err != nil {
		t.Fatal("stale archive invalidated fresh approval", err)
	}
	if _, err := s.Validate(owner, ref); !errors.Is(err, access.ErrDenied) {
		t.Error("old approval revived on restart", err)
	}
}
