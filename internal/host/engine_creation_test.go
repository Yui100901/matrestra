package host

import (
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const graphCreationKey = "526005da-acd3-4cb7-ba9a-d6cb9ba7758f"

func TestGraphCreateRetries(t *testing.T) {
	h := featureFixture(t, engine.Bundle)
	_, actor, binding := h.operator(t, "writer", "engine.create", "engine.read", "engine.edit")
	s := graphService(t, h)
	in := api.SaveGraph{Name: "交付", Draft: graphExample(), RequestID: graphCreationKey}
	type result struct {
		draft api.GraphSummary
		err   error
	}
	replies := make(chan result, 2)
	for range 2 {
		go func() {
			v, err := s.Save(actor, in)
			replies <- result{v, err}
		}()
	}
	one, two := <-replies, <-replies
	if one.err != nil {
		one, two = two, one
	}
	saved := one.draft
	if one.err != nil || saved.ID == "" || saved.Revision != 1 || saved.Latest != 0 ||
		!errors.Is(two.err, access.ErrConflict) || two.draft != (api.GraphSummary{}) {
		t.Fatal("expected one draft and one conflict", one, two)
	}
	bad := in
	bad.Name = "不能覆盖"
	if _, err := s.Save(actor, bad); !errors.Is(err, access.ErrConflict) {
		t.Fatal("changed retry", err)
	}
	bad.RequestID = "bad"
	if _, err := s.Save(actor, bad); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("invalid key", err)
	}
	if _, err := s.Preview(actor, in); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("create key on preview", err)
	}
	edit := in
	edit.ID, edit.Revision, edit.Name = saved.ID, saved.Revision, "修订"
	if _, err := s.Save(actor, edit); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("create key on update", err)
	}
	detail, err := s.Detail(actor, api.GraphRef{ID: saved.ID})
	if err != nil || detail.Name != in.Name || detail.Revision != 1 || len(detail.Versions) != 0 {
		t.Fatal("draft changed", err)
	}
	var graphs, versions, runs, audits int
	err = h.db.Read().QueryRow(`SELECT (SELECT count(*) FROM engine_graphs),
 (SELECT count(*) FROM engine_versions), (SELECT count(*) FROM engine_runs),
 (SELECT count(*) FROM audit_records WHERE action='engine.save' AND outcome='ok')`).Scan(&graphs, &versions, &runs, &audits)
	if err != nil || graphs != 1 || versions != 0 || runs != 0 || audits != 1 {
		t.Fatal(graphs, versions, runs, audits, err)
	}
	edit.RequestID = ""
	if updated, err := s.Save(actor, edit); err != nil || updated.Revision != 2 {
		t.Fatal("edit", err)
	}
	if _, err := s.Save(actor, edit); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale edit", err)
	}
	if _, err := s.Save(actor, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("replayed after edit", err)
	}
	newForm := in
	newForm.RequestID = "ea963853-91c4-4540-bcdb-b352d42adcc8"
	if v, err := s.Save(actor, newForm); err != nil || v.ID == saved.ID {
		t.Fatal("intentional duplicate name", err)
	}
	legacy := in
	legacy.RequestID = ""
	first, err := s.Save(actor, legacy)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := s.Save(actor, legacy); err != nil || v.ID == first.ID {
		t.Fatal("legacy client", err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(actor, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked retry", err)
	}
	_, other, _ := h.operator(t, "other", "engine.create")
	if v, err := s.Save(other, in); err != nil || v.ID == saved.ID {
		t.Fatal("other member", err)
	}
}

func TestGraphCreateRequestSpace(t *testing.T) {
	h := featureFixture(t, engine.Bundle)
	if err := h.s.InstallRoot(t.Context(), testSecret, true); err != nil {
		t.Fatal(err)
	}
	east := mustLogin(t, h.s, "east", "root", testSecret)
	s := graphService(t, h)
	in := api.SaveGraph{Name: "交付", Draft: graphExample(), RequestID: graphCreationKey}
	original, err := s.Save(east, in)
	if err != nil {
		t.Fatal(err)
	}
	west, err := h.s.CreateSpace(east, api.CreateSpace{Slug: "west", Name: "西侧"})
	if err != nil {
		t.Fatal(err)
	}
	session, err := h.s.Switch(east, api.SwitchSpace{ID: west.ID})
	if err != nil {
		t.Fatal(err)
	}
	other := app.WithSession(t.Context(), session)
	if _, err := s.Detail(other, api.GraphRef{ID: original.ID}); err == nil {
		t.Fatal("foreign draft")
	}
	if v, err := s.Save(other, in); err != nil || v.ID == original.ID {
		t.Fatal("other space", err)
	}
}
