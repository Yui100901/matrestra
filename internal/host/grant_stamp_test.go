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
