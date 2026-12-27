package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestRecordedGrantStamp(t *testing.T) {
	h := featureFixture(t, engine.Bundle)
	m, ctx := h.account(t, "approved")
	r := h.create(t, "run", "engine.read", "engine.run")
	b := h.bind(t, m, r, domain.Whole)
	var a access.Subject
	if err := h.s.Run(ctx, "engine.sample", "", func(_ context.Context, _ *sql.Tx, actor access.Subject) error { a = actor; return nil }); err != nil {
		t.Fatal(err)
	}
	stamp := func(who access.Subject) (string, error) {
		var stamp string
		err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
			var err error
			stamp, err = h.s.GrantStamp(ctx, tx, who, access.ObjectCheck{Point: "engine.run", Target: contract.Scope("demo")})
			return err
		})
		return stamp, err
	}
	before, err := stamp(a)
	if err != nil || before == "" {
		t.Fatal("grant", err)
	}
	if same, err := stamp(a); err != nil || same != before {
		t.Fatal("unstable", err)
	}
	stale := a
	stale.MemberRevision++
	if _, err := stamp(stale); !errors.Is(err, access.ErrDenied) {
		t.Fatal("member revision", err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(b)); err != nil {
		t.Fatal(err)
	}
	if _, err := stamp(a); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked", err)
	}
	h.bind(t, m, r, domain.Whole)
	if after, err := stamp(a); err != nil || after == before {
		t.Fatal("restored binding reused stale decision", err)
	}
}

func TestGrantStampScopeSeparation(t *testing.T) {
	h := featureFixture(t, engine.Bundle, vault.Bundle)
	m, ctx := h.account(t, "operator")
	r := h.create(t, "read", "engine.read", "vault.use")
	b := h.bind(t, m, r, domain.Whole)
	var actor access.Subject
	if err := h.s.Run(ctx, "engine.sample", "", func(_ context.Context, _ *sql.Tx, a access.Subject) error { actor = a; return nil }); err != nil {
		t.Fatal(err)
	}
	stamp := func(point string, target api.Scope) (string, error) {
		var digest string
		err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
			var err error
			digest, err = h.s.GrantStamp(ctx, tx, actor, access.ObjectCheck{Point: point, Target: target})
			return err
		})
		return digest, err
	}
	if err := h.s.Run(ctx, "engine.sample", "", func(ctx context.Context, tx *sql.Tx, _ access.Subject) error {
		_, err := h.s.StreamStamp(ctx, tx, access.ObjectCheck{Point: "vault.use"})
		if !errors.Is(err, access.ErrDenied) {
			t.Fatal("stream accepted a space permission", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	first, err := stamp("vault.use", api.Scope{})
	if err != nil || first == "" {
		t.Fatal(err)
	}
	if _, err = stamp("engine.read", api.Scope{}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("empty object", err)
	}
	if _, err = stamp("vault.use", scopeA); !errors.Is(err, access.ErrDenied) {
		t.Fatal("object as space", err)
	}
	if err = h.s.Withdraw(h.admin, withdraw(b)); err != nil {
		t.Fatal(err)
	}
	h.bind(t, m, r, domain.Whole)
	if after, err := stamp("vault.use", api.Scope{}); err != nil || after == first {
		t.Fatal("regrant", err)
	}
}

func TestGrantLookupScopesTimeAndTransaction(t *testing.T) {
	h := featureFixture(t, engine.Bundle)
	m, ctx := h.account(t, "preflight")
	role := h.create(t, "limited", "engine.read")
	sc := contract.Scope("only")
	req := grant(m, role, sc)
	req.EndsAt = h.now.Add(time.Minute).UnixMilli()
	if _, err := h.s.Grant(h.admin, req); err != nil {
		t.Fatal(err)
	}
	var saved access.GrantLookup
	check := access.ObjectCheck{Point: "engine.read", Target: sc}
	err := h.s.Run(ctx, "engine.sample", "", func(ctx context.Context, tx *sql.Tx, actor access.Subject) error {
		lookup, err := h.s.GrantLookup(ctx, tx, actor)
		if err != nil {
			return err
		}
		saved = lookup
		if _, err := h.s.StreamStamp(ctx, tx, check, check); err != nil {
			t.Fatal("repeated checks", err)
		}
		if _, err := h.s.StreamStamp(ctx, tx, check, access.ObjectCheck{Point: check.Point, Target: contract.Scope("outside")}); !errors.Is(err, access.ErrDenied) {
			t.Fatal("reused authorization across stream targets", err)
		}
		digest, err := lookup(tx, check)
		if err != nil {
			return err
		}
		if same, err := h.s.GrantStamp(ctx, tx, actor, check); err != nil || same != digest {
			t.Fatal("stamp mismatch", err)
		}
		for _, scope := range []api.Scope{contract.Scope("outside"), {}} {
			if _, err := lookup(tx, access.ObjectCheck{Point: check.Point, Target: scope}); !errors.Is(err, access.ErrDenied) {
				t.Fatal("scope reuse", err)
			}
		}
		h.now = h.now.Add(time.Minute)
		if _, err = lookup(tx, check); !errors.Is(err, access.ErrDenied) {
			t.Fatal("expired within preflight", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := saved(tx, check)
		return err
	}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("foreign transaction", err)
	}
}

func TestObjectStampDoesNotImpersonateOwner(t *testing.T) {
	h := featureFixture(t, engine.Bundle)
	_, registrar, _ := h.operator(t, "registrar", "iam.members")
	machine, err := h.s.AddMember(registrar, api.AddMember{Kind: "application", Handle: "meter", DisplayName: "Meter"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := h.s.Me(registrar)
	if err != nil {
		t.Fatal(err)
	}
	check := access.ObjectCheck{Point: "engine.read", Target: contract.Scope("demo")}
	stamp := func(space, kind string, checks ...access.ObjectCheck) (string, error) {
		var stamp string
		err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
			var err error
			stamp, err = h.s.ObjectStamp(ctx, tx, space, machine.ID, kind, checks...)
			return err
		})
		return stamp, err
	}
	space := a.Space.ID
	denied := func(space, kind string, checks ...access.ObjectCheck) {
		t.Helper()
		if v, err := stamp(space, kind, checks...); v != "" || !errors.Is(err, access.ErrDenied) {
			t.Fatal(kind, checks, err)
		}
	}
	denied(space, "application", check)
	denied("foreign", "application")
	denied(space, "person")
	denied(space, "automation")
	h.bind(t, machine, h.create(t, "observer", "engine.read"), check.Target)
	h.bind(t, machine, h.create(t, "creator", "engine.create"), domain.Whole)
	before, err := stamp(space, "application", check)
	if err != nil || before == "" {
		t.Fatal(err)
	}
	denied(space, "application", access.ObjectCheck{Point: "engine.read", Target: contract.Scope("other")})
	denied(space, "application", access.ObjectCheck{Point: "engine.create"})
	denied(space, "person", check)
	for i, enabled := range []bool{false, true} {
		if err := h.s.UpdateMember(h.admin, api.UpdateMember{ID: machine.ID, Revision: machine.Revision + int64(i), Enabled: enabled}); err != nil {
			t.Fatal(err)
		}
		if !enabled {
			denied(space, "application", check)
		}
	}
	if after, err := stamp(space, "application", check); err != nil || after == before {
		t.Fatal("membership restored a stale decision", err)
	}
}

func TestWaveGrantReadsAreScopedToActorTimeAndWriter(t *testing.T) {
	h := featureFixture(t, engine.Bundle)
	m, owner := h.account(t, "dispatcher")
	_, reader := h.account(t, "reader")
	r := h.create(t, "narrow", "engine.read")
	target := contract.Scope("one")
	check := access.ObjectCheck{Point: "engine.read", Target: target}
	req := grant(m, r, target)
	req.EndsAt = h.now.Add(time.Minute).UnixMilli()
	binding, err := h.s.Grant(h.admin, req)
	if err != nil {
		t.Fatal(err)
	}
	spaceRole := h.create(t, "designer", "engine.create")
	create := grant(m, spaceRole, domain.Whole)
	create.EndsAt = req.EndsAt
	spaceBinding, err := h.s.Grant(h.admin, create)
	if err != nil {
		t.Fatal(err)
	}
	var first, second access.Subject
	for _, rec := range []struct {
		session context.Context
		subject *access.Subject
	}{{owner, &first}, {reader, &second}} {
		if err := h.s.Run(rec.session, "engine.sample", "", func(_ context.Context, _ *sql.Tx, actor access.Subject) error {
			*rec.subject = actor
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	var prior context.Context
	err = h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		plain, err := h.s.GrantStamp(ctx, tx, first, check)
		if err != nil {
			return err
		}
		if err := h.s.BackgroundSpace(ctx, tx, first, "engine.create"); err != nil {
			return err
		}
		ctx = h.s.WithGrantReads(ctx, tx)
		prior = context.WithoutCancel(ctx)
		allowed := func() {
			t.Helper()
			if err := h.s.BackgroundSpace(ctx, tx, first, "engine.create"); err != nil {
				t.Fatal("valid wave operator", err)
			}
			if got, err := h.s.GrantStamp(ctx, tx, first, check); err != nil || got != plain {
				t.Fatal("unstable grant", err)
			}
		}
		denied := func(a access.Subject, c access.ObjectCheck) {
			t.Helper()
			if _, err := h.s.GrantStamp(ctx, tx, a, c); !errors.Is(err, access.ErrDenied) {
				t.Fatal("reused grant", err)
			}
		}
		noSpace := func(actor access.Subject, point string) {
			t.Helper()
			if err := h.s.BackgroundSpace(ctx, tx, actor, point); !errors.Is(err, access.ErrDenied) {
				t.Fatal("reused space permission", point, err)
			}
		}
		allowed()
		noSpace(second, "engine.create")
		noSpace(first, "engine.read")
		wrong := first
		wrong.Principal = second.Principal
		noSpace(wrong, "engine.create")
		denied(second, check)
		other := first
		other.MemberRevision++
		noSpace(other, "engine.create")
		denied(other, check)
		denied(first, access.ObjectCheck{Point: check.Point, Target: contract.Scope("two")})
		denied(first, access.ObjectCheck{Point: "engine.run", Target: target})
		allowed()
		h.now = h.now.Add(time.Minute)
		noSpace(first, "engine.create")
		denied(first, check)
		h.now = h.now.Add(-time.Minute)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(spaceBinding)); err != nil {
		t.Fatal(err)
	}
	err = h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		if err := h.s.BackgroundSpace(prior, tx, first, "engine.create"); !errors.Is(err, access.ErrDenied) {
			t.Fatal("reused revoked space permission in a later writer", err)
		}
		_, err := h.s.GrantStamp(prior, tx, first, check)
		return err
	})
	if !errors.Is(err, access.ErrDenied) {
		t.Fatal("reused revoked grant in a later writer", err)
	}
}
