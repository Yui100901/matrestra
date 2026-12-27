package host

import (
	"context"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

// Start with the same bootstrap and module admission checks as the host.
// The installer is never silently given business permissions.
func featureFixture(t *testing.T, bundles ...module.Bundle) *roleLab {
	t.Helper()
	h := newLab(t, bundles...)
	s := newAccounts(t, h)
	code, err := s.IssueCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Bootstrap(t.Context(), fixtureInput(code)); err != nil {
		t.Fatal(err)
	}
	actor := mustLogin(t, s, "east", "admin", testSecret)
	account, err := s.Me(actor)
	if err != nil {
		t.Fatal(err)
	}
	h.Manager, err = lifecycle.New(t.Context(), h.bus, h.bundles, s.Authorize)
	if err != nil {
		t.Fatal(err)
	}
	h.Manager.CanSummarize = s.CanSummarize
	lab := &roleLab{h, s, actor, account.Member}
	for _, b := range bundles {
		def, err := module.Parse(b.Manifest)
		if err != nil {
			t.Fatal(err)
		}
		lab.activate(t, def.ID, true)
	}
	return lab
}

func (h *roleLab) activate(t *testing.T, id string, on bool) {
	t.Helper()
	p, err := h.Preview(h.admin, id, on)
	if err != nil || p.Token == "" {
		t.Fatal(id, err)
	}
	if _, err := h.Apply(h.admin, p.Token); err != nil {
		t.Fatal(id, err)
	}
}

func (h *roleLab) operator(t *testing.T, name string, points ...string) (api.Member, context.Context, api.Binding) {
	t.Helper()
	member, actor := h.account(t, name)
	b := h.bind(t, member, h.create(t, "role-"+name, points...), domain.Whole)
	return member, actor, b
}
func (h *roleLab) runtime() access.Runtime { return access.Runtime{Bus: h.bus, Authority: h.s} }
func (h *roleLab) keyFor(t *testing.T, purpose string) []byte {
	t.Helper()
	k, err := h.db.Subkey(t.Context(), h.key, purpose)
	if err != nil {
		t.Fatal(err)
	}
	return k
}
func operatorProof() api.Proof { return api.Proof{Password: testSecret + "-rotated"} }
