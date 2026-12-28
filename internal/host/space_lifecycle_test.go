package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func (h *roleLab) spaceStatus(t *testing.T, id string) api.SpaceLifecycle {
	t.Helper()
	v, err := h.s.SpaceLifecycle(h.admin, api.SpaceDetailQuery{ID: id})
	if err != nil || v.ID != id || v.Stamp == "" {
		t.Fatalf("status %+v %v", v, err)
	}
	return v
}

func (h *roleLab) spaceTicket(t *testing.T, id, action string) api.SpaceTransitionApply {
	t.Helper()
	v := h.spaceStatus(t, id)
	in := api.SpaceTransition{ID: id, Action: action, Stamp: v.Stamp}
	impact, err := h.s.SpacePreview(h.admin, in)
	if err != nil || impact.Before != v || impact.Action != action {
		t.Fatalf("preview %s %+v %v", action, impact, err)
	}
	ticket, err := h.s.SpaceReview(h.admin, api.SpaceTransitionReview{Change: in, Proof: api.Proof{Password: testSecret}})
	if err != nil || ticket.Token == "" {
		t.Fatalf("review %s %+v %v", action, ticket, err)
	}
	return api.SpaceTransitionApply{Change: in, Token: ticket.Token}
}

func (h *roleLab) moveSpace(t *testing.T, id, action string) api.SpaceLifecycle {
	t.Helper()
	in := h.spaceTicket(t, id, action)
	out, err := h.s.SpaceApply(h.admin, in)
	if err != nil || out.ID != id || out.Stamp == in.Change.Stamp {
		t.Fatalf("apply %s %+v %v", action, out, err)
	}
	if _, err := h.s.SpaceApply(h.admin, in); err == nil {
		t.Fatal("accepted reused confirmation")
	}
	return out
}

func TestSpaceLifecycleReceiptAndIndependentAdmissions(t *testing.T) {
	h := rolesFixture(t)
	if err := h.s.InstallRoot(t.Context(), testSecret, true); err != nil {
		t.Fatal(err)
	}
	east, err := h.s.Me(h.admin)
	if err != nil {
		t.Fatal(err)
	}
	primary := h.spaceStatus(t, east.Space.ID)
	if !primary.Primary || primary.CanPause || primary.CanArchive || primary.CanResume {
		t.Fatal(primary)
	}
	if _, err := h.s.SpacePreview(h.admin, api.SpaceTransition{ID: primary.ID, Action: "pause", Stamp: primary.Stamp}); !errors.Is(err, app.ErrDenied) {
		t.Fatal(err)
	}
	west, err := h.s.CreateSpace(h.admin, api.CreateSpace{Slug: "west", Name: "并行空间"})
	if err != nil {
		t.Fatal(err)
	}
	a := mustLogin(t, h.s, west.Slug, "root", testSecret)
	b := mustLogin(t, h.s, east.Space.Slug, "root", testSecret)
	wa := mustLogin(t, h.s, west.Slug, h.owner.Handle, testSecret)
	w, err := h.s.Me(wa)
	if err != nil {
		t.Fatal(err)
	}
	westLab := &roleLab{h.lab, h.s, a, w.Member}
	westLab.bind(t, w.Member, westLab.create(t, "笔记", "notes.read", "notes.write"), domain.Whole)
	op, err := h.Start(a, "notes")
	if err != nil {
		t.Fatal(err)
	}
	ticket := h.spaceTicket(t, west.ID, "pause")
	if _, err = h.s.SpaceApply(b, ticket); err == nil {
		t.Fatal("confirmation not bound to session")
	}
	other, err := h.Start(a, "notes")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.s.SpaceApply(h.admin, ticket); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("in-flight count changed: %v", err)
	}
	stale := h.spaceTicket(t, west.ID, "pause")
	if err := h.s.RenameSpace(h.admin, api.RenameSpace{ID: west.ID, Previous: west.Name, Name: "已改名"}); err != nil {
		t.Fatal(err)
	}
	if _, err = h.s.SpaceApply(h.admin, stale); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("revision changed: %v", err)
	}
	paused := h.moveSpace(t, west.ID, "pause")
	if paused.State != work.SpaceDraining || paused.Work.Receipts != 2 || paused.CanArchive || !paused.CanResume {
		t.Fatal(paused)
	}
	if _, err := h.s.SpacePreview(h.admin, api.SpaceTransition{ID: west.ID, Action: "archive", Stamp: paused.Stamp}); !errors.Is(err, app.ErrConflict) {
		t.Fatal(err)
	}
	if _, err := h.Start(a, "notes"); !errors.Is(err, work.ErrUnavailable) {
		t.Fatal(err)
	}
	var readCtx context.Context
	var reader access.Subject
	if err := h.s.LocalRead(wa, "notes.read", "notes.read", func(ctx context.Context, tx *sql.Tx, actor access.Subject) error {
		readCtx, reader = ctx, actor
		if err := h.s.BackgroundSpace(ctx, tx, actor, "notes.read"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE memberships SET enabled=enabled WHERE id=?", actor.Member); err == nil {
			t.Fatal("local reader could write")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.db.Write(readCtx, func(ctx context.Context, tx *sql.Tx) error {
		return h.s.BackgroundSpace(ctx, tx, reader, "notes.read")
	}); !errors.Is(err, work.ErrUnavailable) {
		t.Fatal("reader exemption survived transaction", err)
	}
	if _, err := h.s.AddMember(wa, api.AddMember{Handle: "blocked", Kind: "device", DisplayName: "停写"}); !errors.Is(err, work.ErrUnavailable) {
		t.Fatal(err)
	}
	if err := h.s.RenameSpace(h.admin, api.RenameSpace{ID: west.ID, Previous: "已改名", Name: "不能改"}); !errors.Is(err, work.ErrUnavailable) {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{"timer", "tick"}, {"queue", "collect"}, {"listener", "listen"}, {"subscription", "updates"}} {
		err := h.Invoke(a, "notes", pair[0], pair[1], func(context.Context, *sql.Tx, lifecycle.Identity) error { t.Fatal("unexpected dispatch"); return nil })
		if !errors.Is(err, work.ErrUnavailable) {
			t.Fatal(pair, err)
		}
	}
	if err := h.Receipt(b, "notes", op); !errors.Is(err, lifecycle.ErrDenied) {
		t.Fatal("other space", err)
	}
	if err := h.Receipt(wa, "notes", op); !errors.Is(err, lifecycle.ErrDenied) {
		t.Fatal("other actor", err)
	}
	if err := h.Receipt(a, "notes", op); err != nil {
		t.Fatal(err)
	}
	if err := h.Receipt(a, "notes", op); err != nil {
		t.Fatal(err)
	}
	bOp, err := h.Start(b, "notes")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Receipt(b, "notes", bOp); err != nil {
		t.Fatal(err)
	}
	if err := h.Receipt(a, "notes", other); err != nil {
		t.Fatal(err)
	}
	if after := h.spaceStatus(t, west.ID); after.Work.Receipts != 0 || !after.CanArchive {
		t.Fatal(after)
	}
	archived := h.moveSpace(t, west.ID, "archive")
	if archived.State != work.SpaceArchived || archived.CanPause || archived.CanArchive || !archived.CanResume {
		t.Fatal(archived)
	}
	if account, err := h.s.Me(a); err != nil || account.SpaceState != work.SpaceArchived {
		t.Fatal(account, err)
	}
	if _, err := h.Start(a, "notes"); !errors.Is(err, work.ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := h.s.Switch(a, api.SwitchSpace{ID: east.Space.ID}); err != nil {
		t.Fatal(err)
	}
	resumed := h.moveSpace(t, west.ID, "resume")
	if resumed.State != work.SpaceActive || !resumed.CanPause || resumed.CanResume {
		t.Fatal(resumed)
	}
	if _, err := h.Start(wa, "notes"); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"space.pause", "space.archive", "space.resume", "space.pause.review", "space.archive.review", "space.resume.review"} {
		var count int
		if err := h.db.Read().QueryRowContext(t.Context(), "SELECT count(*) FROM audit_records WHERE space_id=? AND target=? AND subject=? AND action=? AND outcome='ok'", west.ID, west.ID, w.Member.ID, action).Scan(&count); err != nil || count < 1 {
			t.Fatal(action, count, err)
		}
	}
}

func TestSpaceLifecycleRecoverySeatAndAuthority(t *testing.T) {
	h := rolesFixture(t)
	manager, ctx := h.account(t, "manager")
	grant := h.bind(t, manager, h.builtin(t, "platform_admin"), domain.Whole)
	west, err := h.s.CreateSpace(ctx, api.CreateSpace{Slug: "private", Name: "受管理"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.SpaceLifecycle(h.admin, api.SpaceDetailQuery{ID: west.ID}); !errors.Is(err, app.ErrDenied) {
		t.Fatal("no target membership", err)
	}
	v, err := h.s.SpaceLifecycle(ctx, api.SpaceDetailQuery{ID: west.ID})
	if err != nil || !v.CanPause {
		t.Fatal(v, err)
	}
	change := api.SpaceTransition{ID: west.ID, Action: "pause", Stamp: v.Stamp}
	proof := api.SpaceTransitionReview{Proof: operatorProof(), Change: change}
	ticket, err := h.s.SpaceReview(ctx, proof)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.s.SpaceApply(ctx, api.SpaceTransitionApply{Change: change, Token: ticket.Token}); err != nil {
		t.Fatal(err)
	}
	if err = h.s.Withdraw(h.admin, withdraw(grant)); !errors.Is(err, app.ErrLastAdmin) {
		t.Fatalf("stranded recovery seat: %v", err)
	}
	v, err = h.s.SpaceLifecycle(ctx, api.SpaceDetailQuery{ID: west.ID})
	if err != nil || !v.CanResume {
		t.Fatal(v, err)
	}
	proof.Change = api.SpaceTransition{ID: west.ID, Action: "resume", Stamp: v.Stamp}
	ticket, err = h.s.SpaceReview(ctx, proof)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.s.SpaceApply(ctx, api.SpaceTransitionApply{Change: proof.Change, Token: ticket.Token}); err != nil {
		t.Fatal(err)
	}
	if err = h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	if _, err = h.s.SpaceLifecycle(ctx, api.SpaceDetailQuery{ID: west.ID}); !errors.Is(err, app.ErrDenied) {
		t.Fatal("stale source authority", err)
	}
}
