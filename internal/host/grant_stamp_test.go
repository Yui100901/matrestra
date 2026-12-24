package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/engine"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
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
