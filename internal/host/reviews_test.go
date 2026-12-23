package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/modules/notes"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

type reviewLab struct {
	*roleLab
	alice, bob          api.Member
	applicant, reviewer context.Context
	request, approval   api.Binding
	ref                 api.ObjectRef
}

func reviewFixture(t *testing.T) *reviewLab {
	t.Helper()
	h := rolesFixture(t)
	alice, applicant := h.account(t, "publisher")
	bob, reviewer := h.account(t, "reviewer")
	grant := h.bind(t, alice, h.builtin(t, "publisher"), domain.Whole)
	approval := h.bind(t, bob, h.builtin(t, "approver"), domain.Whole)
	return &reviewLab{h, alice, bob, applicant, reviewer, grant, approval, h.ref(t, "gamma")}
}
func (h *reviewLab) pending(t *testing.T) api.Review {
	t.Helper()
	d, err := h.s.RequestReview(h.applicant, h.ref)
	if err != nil || d.State != "pending" || d.Revision != 1 {
		t.Fatal("request", err)
	}
	return d
}
func (h *reviewLab) approved(t *testing.T) api.Review {
	t.Helper()
	d, err := h.s.ApproveReview(h.reviewer, h.pending(t).ReviewRef)
	if err != nil || d.State != "approved" || d.Revision != 2 {
		t.Fatal("approve", err)
	}
	return d
}

func TestR4IndependentPeopleAndSingleConsumption(t *testing.T) {
	h := reviewFixture(t)
	// Even a second session with the approval duty and administrative
	// authority cannot approve another request by this same person.
	h.bind(t, h.alice, h.builtin(t, "approver"), domain.Whole)
	h.bind(t, h.alice, h.builtin(t, "space_admin"), domain.Whole)
	h.bind(t, h.bob, h.builtin(t, "publisher"), domain.Whole)
	c := h.server(t)
	login := func(m api.Member) string {
		_, token := c.send("/api/v1/login", api.Login{Space: "east", Handle: m.Handle, Password: testSecret + "-rotated"}, "", 200)
		return token
	}
	const path = "/api/v1/objects/reviews"
	first, second, other := login(h.alice), login(h.alice), login(h.bob)
	for _, name := range []string{"alpha", "frozen", "unlicensed"} {
		c.send(path, h.roleLab.ref(t, name), first, 403)
	}
	raw, _ := c.send(path, h.ref, first, 200)
	var d api.Review
	if err := json.Unmarshal(raw, &d); err != nil || d.State != "pending" {
		t.Fatal(err)
	}
	c.send(path+"/approve", d.ReviewRef, first, 403)
	c.send(path+"/approve", d.ReviewRef, second, 403)
	c.send(path+"/approve", map[string]any{"module": "notes", "id": d.ID, "revision": 1, "memberId": h.bob.ID}, first, 400)
	c.send(path+"/execute", d.ReviewRef, first, 403)
	raw, _ = c.send(path+"/approve", d.ReviewRef, other, 200)
	c.send(path+"/approve", d.ReviewRef, other, 403)
	if err := json.Unmarshal(raw, &d); err != nil || d.State != "approved" {
		t.Fatal(err)
	}
	c.send(path+"/execute", d.ReviewRef, other, 403)
	h.effectCount(t, "notes.release", 0)
	ch := make(chan error, 8)
	for range cap(ch) {
		go func() {
			result, err := h.s.ExecuteReview(h.applicant, d.ReviewRef)
			if err == nil && (result.State != "consumed" || result.Revision != 3) {
				err = errors.New("missing receipt")
			}
			ch <- err
		}()
	}
	ok := 0
	for range cap(ch) {
		if err := <-ch; err == nil {
			ok++
		} else if !errors.Is(err, app.ErrDenied) {
			t.Fatal(err)
		}
	}
	if ok != 1 {
		t.Fatal("successful consumptions", ok)
	}
	c.send(path+"/execute", d.ReviewRef, first, 403)
	h.effectCount(t, "notes.release", 1)
	var n int
	if err := h.db.Read().QueryRow("SELECT count(*) FROM audit_records WHERE target=? AND action IN ('notes.request','notes.approve','notes.release') AND outcome='ok'", d.ID).Scan(&n); err != nil || n != 3 {
		t.Fatal("missing decision audit", n, err)
	}
}

func TestR4RecheckAuthorizationBeforeEffect(t *testing.T) {
	h := reviewFixture(t)
	deny := func(s *app.Service, d api.Review) {
		t.Helper()
		if _, err := s.ExecuteReview(h.applicant, d.ReviewRef); !errors.Is(err, app.ErrDenied) {
			t.Fatal("stale approval", err)
		}
		h.effectCount(t, "notes.release", 0)
	}
	d := h.approved(t)
	if err := h.s.Withdraw(h.admin, withdraw(h.approval)); err != nil {
		t.Fatal(err)
	}
	deny(h.s, d)
	h.bind(t, h.bob, h.builtin(t, "approver"), domain.Whole)
	deny(h.s, d)
	d = h.approved(t)
	if err := h.s.Withdraw(h.admin, withdraw(h.request)); err != nil {
		t.Fatal(err)
	}
	deny(h.s, d)
	h.bind(t, h.alice, h.builtin(t, "publisher"), domain.Whole)
	deny(h.s, d)
	d = h.approved(t)
	h.toggle(t, false)
	deny(h.s, d)
	h.toggle(t, true)
	h.now = h.now.Add(app.ReviewLifetime)
	deny(h.s, d)
	d = h.approved(t)
	for _, change := range []func(*module.Target){
		func(t *module.Target) { t.Revision++ },
		func(t *module.Target) { t.Scope.Node = "replacement" },
		func(t *module.Target) { t.Licensed = false },
		func(t *module.Target) { t.TriggerAllowed = false },
	} {
		bundles := slices.Clone(h.bundles)
		modified := *notes.Bundle.Objects
		modified.List = func(ctx context.Context, tx *sql.Tx, space string) ([]module.Target, error) {
			items, err := notes.Bundle.Objects.List(ctx, tx, space)
			for i := range items {
				if items[i].ID == h.ref.ID {
					change(&items[i])
				}
			}
			return items, err
		}
		bundles[2].Objects = &modified
		s, err := app.New(h.bus, bundles)
		if err != nil {
			t.Fatal(err)
		}
		deny(s, d)
	}
	if err := h.s.UpdateMember(h.admin, api.UpdateMember{ID: h.bob.ID, Revision: h.bob.Revision, Enabled: false}); err != nil {
		t.Fatal(err)
	}
	deny(h.s, d)
	if err := h.s.UpdateMember(h.admin, api.UpdateMember{ID: h.bob.ID, Revision: h.bob.Revision + 1, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	deny(h.s, d)
}

func TestR4ConsumptionAndAuditAreAtomic(t *testing.T) {
	h := reviewFixture(t)
	d := h.approved(t)
	ctx := t.Context()
	trigger := func(q string) {
		t.Helper()
		if err := h.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error { _, err := tx.ExecContext(ctx, q); return err }); err != nil {
			t.Fatal(err)
		}
	}
	trigger(`CREATE TRIGGER reject_release BEFORE INSERT ON audit_records WHEN NEW.action='notes.release'
 BEGIN SELECT RAISE(ABORT,'injected'); END`)
	if out, err := h.s.ExecuteReview(h.applicant, d.ReviewRef); err == nil || out.ID != "" {
		t.Fatal("missing rollback")
	}
	h.effectCount(t, "notes.release", 0)
	trigger("DROP TRIGGER reject_release")
	if _, err := h.s.ExecuteReview(h.applicant, d.ReviewRef); err != nil {
		t.Fatal("approval consumed by aborted transaction", err)
	}
	h.effectCount(t, "notes.release", 1)
}
