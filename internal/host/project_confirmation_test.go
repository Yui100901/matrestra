package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestProjectCreateOnceAndRecheckSession(t *testing.T) {
	h := newProjectLab(t)
	s := h.service
	c := api.ProjectChange{Action: "create", Name: "演示"}
	if _, err := s.Review(h.ctx, api.ProjectReview{Change: c}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("ordinary save issued ticket", err)
	}
	_, read, _ := h.operator(t, "reader", "projects.read")
	in := api.ApplyProject{Change: c, RequestID: "de488235-e3f7-4a55-be52-144618b7ecaf"}
	if _, err := s.Apply(read, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("read-only create", err)
	}
	for _, bad := range []api.ApplyProject{
		{Change: c, Token: "bogus"},
		{Change: c, RequestID: "invalid"},
		{Change: api.ProjectChange{Action: "create", Name: "组合操作", Target: "target"}},
	} {
		if _, err := s.Apply(h.ctx, bad); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("mixed direct save", err)
		}
	}
	done := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := s.Apply(h.ctx, in)
			done <- err
		}()
	}
	a, b := <-done, <-done
	if !(a == nil && errors.Is(b, access.ErrConflict) || b == nil && errors.Is(a, access.ErrConflict)) {
		t.Fatal("duplicate create", a, b)
	}
	page, err := s.Search(read, api.ProjectQuery{})
	if err != nil || page.Total != 1 || len(page.Items) != 1 {
		t.Fatal("duplicate written", page, err)
	}
	p := page.Items[0]
	in.Change.Name = "重试"
	if _, err := s.Apply(h.ctx, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("reused key", err)
	}
	// Existing clients without keys and separate requests with an identical
	// display name remain valid. Project IDs distinguish these resources.
	same := h.changeProject(t, c)
	if same.ID == p.ID {
		t.Fatal("display name used as ID")
	}
	env := api.ProjectChange{Action: "environment", ProjectID: p.ID, Revision: p.Revision, Name: "空环境"}
	if _, err := s.Apply(read, api.ApplyProject{Change: env}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("read-only environment", err)
	}
	env.Target = "target"
	if _, err := s.Apply(h.ctx, api.ApplyProject{Change: env}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("attached a resource to a plain environment save", err)
	}
	env.Target = ""
	h.changeProject(t, env)
	if err := h.s.Logout(h.ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(h.ctx, api.ApplyProject{Change: c}); err == nil {
		t.Fatal("write after logout")
	}
}

func TestProjectImpactBindsPreviewAndCommand(t *testing.T) {
	h := newProjectLab(t)
	s := h.service
	link := h.workspace(t, "范围")
	v, err := s.Preview(h.ctx, link)
	if err != nil || v.Stamp == "" || !v.RequiresProof {
		t.Fatal(v, err)
	}
	if _, err := s.Apply(h.ctx, api.ApplyProject{Change: link}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unconfirmed link", err)
	}
	h.facts.GroupsDigest = "new-group"
	if _, err := s.Review(h.ctx, api.ProjectReview{Change: link, Stamp: v.Stamp}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale preview", err)
	}
	_, in := h.prepare(t, link)
	other := in
	other.Change.Fields = []string{"summary"}
	if _, err := s.Apply(h.ctx, other); !errors.Is(err, access.ErrConflict) {
		t.Fatal("changed fields", err)
	}
	if _, err := s.Apply(h.ctx, in); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(h.ctx, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("replay", err)
	}
	del := api.ProjectChange{Action: "delete", ProjectID: link.ProjectID, Revision: link.Revision + 1}
	impact, drop := h.prepare(t, del)
	if impact.Blocked || len(impact.Environments) != 1 || len(impact.References) != 1 {
		t.Fatal("incomplete impact", impact)
	}
	if len(impact.EnvironmentDetails) != 1 || impact.EnvironmentDetails[0].Name != "测试" ||
		len(impact.Removals) != 1 || impact.Removals[0].Name != "共用节点" {
		t.Fatal("missing project preview labels", impact)
	}
	if err := h.s.CancelConfirmation(h.ctx, api.CancelTicket{Token: drop.Token}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(h.ctx, drop); !errors.Is(err, access.ErrDenied) {
		t.Fatal("cancelled delete", err)
	}
	if _, err := s.Detail(h.ctx, api.ProjectRef{ID: link.ProjectID}); err != nil {
		t.Fatal("preview wrote data", err)
	}
	// Old forms posted proof and did not send a preview stamp.
	ticket, err := s.Review(h.ctx, api.ProjectReview{Change: del, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(h.ctx, api.ApplyProject{Change: del, Token: ticket.Token}); err != nil {
		t.Fatal("legacy apply", err)
	}
}

func TestProjectNameWritesAreAtomicWithAudit(t *testing.T) {
	h := newProjectLab(t)
	s := h.service
	link := h.workspace(t, "旧项目名")
	rename := api.ProjectChange{ProjectID: link.ProjectID, Revision: link.Revision, Name: "新项目名", Action: "rename"}
	p := h.changeProject(t, rename)
	if p.ID != link.ProjectID || p.Name != rename.Name {
		t.Fatal(p)
	}
	for _, stale := range []api.ProjectChange{
		rename,
		{ProjectID: p.ID, Revision: p.Revision, Action: "environment", Name: "测试"},
		{ProjectID: p.ID, Revision: p.Revision, Action: "environment", Environment: link.Environment, EnvironmentRevision: 2, Name: "旧环境修订"},
	} {
		if _, err := s.Apply(h.ctx, api.ApplyProject{Change: stale}); !errors.Is(err, access.ErrConflict) {
			t.Fatal("stale or duplicate", stale.Action, err)
		}
	}
	d, err := s.Detail(h.ctx, api.ProjectRef{ID: p.ID})
	if err != nil || len(d.Environments) != 1 || d.Environments[0].ID != link.Environment {
		t.Fatal("lost environment", err)
	}
	for action, target := range map[string]string{
		"create": p.ID + ".1", "environment": p.ID + "." + link.Environment + ".2", "rename": p.ID + ".3",
	} {
		var n int
		err := h.db.Read().QueryRowContext(t.Context(), "SELECT count(*) FROM audit_records WHERE subject=? AND action=? AND target=? AND outcome='ok'", h.binding.MemberID, "projects."+action, target).Scan(&n)
		if err != nil || n != 1 {
			t.Fatal("audit", action, n, err)
		}
	}
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "CREATE TRIGGER reject_project_save BEFORE INSERT ON audit_records WHEN NEW.action='projects.rename' BEGIN SELECT RAISE(ABORT,'injected'); END;")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	rename.Revision, rename.Name = p.Revision, "应回滚"
	if _, err := s.Apply(h.ctx, api.ApplyProject{Change: rename}); err == nil {
		t.Fatal("audit failure ignored")
	}
	d, err = s.Detail(h.ctx, api.ProjectRef{ID: p.ID})
	if err != nil || d.Project.Name != p.Name || d.Project.Revision != p.Revision {
		t.Fatal("partial write on audit failure", err)
	}
}
