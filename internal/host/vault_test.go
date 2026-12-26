package host

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	vaultapp "github.com/Yui100901/matrestra/internal/modules/vault/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestVaultVersionAndConsumerIsolation(t *testing.T) {
	h := featureFixture(t, vault.Bundle)
	_, manager, _ := h.operator(t, "manager", "vault.manage", "platform.audit")
	member, user, grant := h.operator(t, "caller", "vault.use")
	_, other, _ := h.operator(t, "second", "vault.use")
	s, err := vaultapp.New(h.runtime(), h.keyFor(t, vaultapp.KeyPurpose))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.List(user); !errors.Is(err, access.ErrDenied) {
		t.Fatal("caller could list credentials", err)
	}
	if _, err := s.References(manager); !errors.Is(err, access.ErrDenied) {
		t.Fatal("manager could use", err)
	}
	if _, err := s.List(h.admin); !errors.Is(err, access.ErrDenied) {
		t.Fatal("installer had implicit grant", err)
	}
	first, next := rand.Text(), rand.Text()
	review := func(c api.VaultChange, value string) api.VaultApply {
		t.Helper()
		if _, err := s.Preview(manager, c); err != nil {
			t.Fatal(c.Action, err)
		}
		ticket, err := s.Review(manager, api.VaultReview{Change: c, Proof: operatorProof(), Value: value})
		if err != nil {
			t.Fatal(c.Action, err)
		}
		return api.VaultApply{Change: c, Token: ticket.Token, Value: value}
	}
	apply := func(in api.VaultApply) api.Credential {
		t.Helper()
		v, err := s.Apply(manager, in)
		if err != nil {
			t.Fatal(in.Change.Action, err)
		}
		return v
	}
	create := review(api.VaultChange{Action: "create", Name: "发布", Purpose: "delivery"}, first)
	changed := create
	changed.Value = next
	if _, err := s.Apply(manager, changed); !errors.Is(err, access.ErrConflict) {
		t.Fatal("value substitution", err)
	}
	v := apply(create)
	if _, err := s.Apply(manager, create); err == nil {
		t.Fatal("replay")
	}
	change := func(action string) api.VaultChange {
		return api.VaultChange{Action: action, ID: v.ID, Revision: v.Revision}
	}
	attach := func(kind string) {
		t.Helper()
		c := change("attach")
		c.Kind, c.Target, c.MemberID = kind, "node-A", member.ID
		v = apply(review(c, ""))
	}
	checkCount := func(n int) {
		t.Helper()
		page, err := s.List(manager)
		if err != nil || len(page) != 1 || page[0].ID != v.ID || page[0].ReferenceCount != n {
			t.Fatal("current version reference count", n, page, err)
		}
	}
	checkCount(0)
	for _, kind := range []string{"connection", "plan", "job"} {
		attach(kind)
	}
	checkCount(3)
	impact, err := s.Preview(manager, change("rotate"))
	if err != nil || len(impact.Consumers) != 3 || len(impact.Versions) != 1 {
		t.Fatal("missing impact", err)
	}
	list, err := s.References(user)
	if err != nil || len(list) != 3 {
		t.Fatal("references", err)
	}
	if r, err := s.References(other); err != nil || len(r) != 0 {
		t.Fatal("cross-member disclosure", err)
	}
	ref := list[0].VaultUse
	called := false
	deny := func(ctx context.Context, in api.VaultUse) {
		t.Helper()
		if err := s.WithReference(ctx, in, func([]byte) error { called = true; return nil }); !errors.Is(err, access.ErrDenied) || called {
			t.Fatal("unexpected use", err)
		}
	}
	deny(other, ref)
	deny(manager, ref)
	for i := range 5 {
		wrong := ref
		switch i {
		case 0:
			wrong.Kind = "unknown"
		case 1:
			wrong.Purpose = "model"
		case 2:
			wrong.Target = "node-B"
		case 3:
			wrong.Version++
		case 4:
			wrong.ReferenceID = "unknown"
		}
		deny(user, wrong)
	}
	if err := s.WithReference(user, ref, func(secret []byte) error {
		if !bytes.Equal(secret, []byte(first)) {
			t.Fatal("wrong version")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Another authorized change must invalidate the old impact confirmation.
	stale := review(change("rotate"), next)
	v = apply(review(change("pause"), ""))
	if _, err := s.Apply(manager, stale); !errors.Is(err, access.ErrConflict) {
		t.Fatal("old impact", err)
	}
	deny(user, ref)
	v = apply(review(change("rotate"), next))
	if v.Version != 2 || v.State != "active" {
		t.Fatal("rotation")
	}
	for _, r := range list {
		deny(user, r.VaultUse)
	}
	checkCount(0)
	attach("plan")
	checkCount(1)
	detail, err := s.Preview(manager, change("inspect"))
	if err != nil || len(detail.Consumers) != 4 || len(detail.Versions) != 2 {
		t.Fatal("history", err)
	}
	var current api.VaultUse
	for _, r := range detail.Consumers {
		if r.Version == 2 {
			current = r.VaultUse
		} else if r.State != "rotated" {
			t.Fatal("stale reference remained active")
		}
	}
	if err := s.Probe(user, current); err != nil {
		t.Fatal(err)
	}
	// A different purpose key cannot open even an otherwise valid reference.
	foreign, err := vaultapp.New(h.runtime(), h.keyFor(t, "different-purpose"))
	if err != nil {
		t.Fatal(err)
	}
	if err := foreign.Probe(user, current); !errors.Is(err, access.ErrDenied) {
		t.Fatal("foreign key", err)
	}
	h.activate(t, "vault", false)
	deny(user, current)
	h.activate(t, "vault", true)
	if err := h.s.Withdraw(h.admin, api.Withdrawal{ID: grant.ID, Revision: grant.Revision}); err != nil {
		t.Fatal(err)
	}
	deny(user, current)
	drop := change("withdraw")
	drop.ReferenceID = current.ReferenceID
	v = apply(review(drop, ""))
	audit, err := h.s.Audit(manager)
	if err != nil || len(audit) == 0 {
		t.Fatal("audit", err)
	}
	if err := h.db.Write(t.Context(), expireRestored(h.bundles)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.List(manager); !errors.Is(err, access.ErrSession) {
		t.Fatal("restored user session survived")
	}
	signed := mustLogin(t, h.s, "east", "manager", operatorProof().Password)
	credentials, err := s.List(signed)
	if err != nil || len(credentials) != 1 || credentials[0].ReferenceCount != 0 || credentials[0].State != "paused" || credentials[0].Revision != v.Revision+1 {
		t.Fatal("restore must not reactivate credentials", err)
	}
	var sealed []byte
	if err := h.db.Read().QueryRow("SELECT ciphertext FROM vault_versions WHERE credential_id=? AND version=1", v.ID).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal([]any{impact, list, detail, audit})
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{first, next, operatorProof().Password, create.Token} {
		if bytes.Contains(raw, []byte(secret)) || bytes.Contains(sealed, []byte(secret)) {
			t.Fatal("plaintext in projection or storage")
		}
	}
}
