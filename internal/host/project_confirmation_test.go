package host

import (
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
