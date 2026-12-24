package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"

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
