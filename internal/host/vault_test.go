package host

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	vaultapp "github.com/Yui100901/matrestra/internal/modules/vault/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestVaultDirectCreateAndBoundImpact(t *testing.T) {
	h := featureFixture(t, vault.Bundle)
	manager, actor, authority := h.operator(t, "manager", "vault.manage")
	holder, user, _ := h.operator(t, "consumer", "vault.use")
	s, err := vaultapp.New(h.runtime(), h.keyFor(t, vaultapp.KeyPurpose))
	if err != nil {
		t.Fatal(err)
	}
	save := api.VaultApply{Change: api.VaultChange{Action: "create", Name: "业务连接", Purpose: "connection"}, Value: rand.Text()}
	if _, err := s.Apply(user, save); !errors.Is(err, access.ErrDenied) {
		t.Fatal("use implies create", err)
	}
	for _, invalid := range []api.VaultApply{
		{Change: save.Change},
		{Change: save.Change, Value: strings.Repeat("密", 5500)},
		{Change: save.Change, Value: save.Value, Token: "invalid"},
		{Change: api.VaultChange{Action: "create", Name: save.Change.Name, Purpose: "connection", MemberID: holder.ID}, Value: save.Value},
	} {
		if _, err := s.Apply(actor, invalid); err == nil {
			t.Fatal("malformed create accepted")
		}
	}
	results := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := s.Apply(actor, save)
			results <- err
		}()
	}
	one, two := <-results, <-results
	if one != nil && two != nil || !errors.Is(errors.Join(one, two), access.ErrConflict) {
		t.Fatal("duplicate create was not rejected", one, two)
	}
	all, err := s.List(actor)
	if err != nil || len(all) != 1 {
		t.Fatal("creation count", err)
	}
	v := all[0]
	count := func(action, target string, want int) {
		t.Helper()
		var n int
		err := h.db.Read().QueryRowContext(t.Context(), `SELECT count(*) FROM audit_records
 WHERE subject=? AND action=? AND target=? AND outcome='ok'`, manager.ID, action, target).Scan(&n)
		if err != nil || n != want {
			t.Fatal("audit", action, n, err)
		}
	}
	count("vault.create", v.ID, 1)
	count("confirmation.issue", "vault.create", 0)
	count("impact.issue", "vault.create", 0)
	inspect := api.VaultChange{Action: "inspect", ID: v.ID, Revision: v.Revision}
	detail, err := s.Preview(actor, inspect)
	if err != nil || len(detail.Consumers) != 0 || len(detail.Versions) != 1 {
		t.Fatal("first version granted use", err)
	}
	if _, err := s.Apply(actor, api.VaultApply{Change: inspect}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("submitted inspection", err)
	}
	for _, target := range []string{"endpoint-A", "endpoint-B"} {
		c := api.VaultChange{Action: "attach", ID: v.ID, Revision: v.Revision, Kind: "connection", Target: target, MemberID: holder.ID}
		if ticket, err := s.Review(actor, api.VaultReview{Change: c}); err == nil || ticket.Token != "" {
			t.Fatal("assigned without identity")
		}
		if _, err := s.Apply(actor, api.VaultApply{Change: c}); err == nil {
			t.Fatal("assigned without ticket")
		}
		ticket, err := s.Review(actor, api.VaultReview{Change: c, Proof: operatorProof()})
		if err != nil {
			t.Fatal(err)
		}
		v, err = s.Apply(actor, api.VaultApply{Change: c, Token: ticket.Token})
		if err != nil {
			t.Fatal(err)
		}
	}
	refs, err := s.References(user)
	if err != nil || len(refs) != 2 {
		t.Fatal("assigned references", err)
	}
	if refs[0].CredentialName != "" || refs[1].CredentialName != "" {
		t.Fatal("credential label exposed to use-only member")
	}
	view := h.bind(t, holder, h.create(t, "读取凭据名称", "vault.manage"), domain.Whole)
	named, err := s.References(user)
	if err != nil || len(named) != 2 || named[0].CredentialName != v.Name || named[1].CredentialName != v.Name {
		t.Fatal("missing scoped labels", err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(view)); err != nil {
		t.Fatal(err)
	}
	again, err := s.References(user)
	if err != nil || len(again) != 2 || again[0].CredentialName != "" {
		t.Fatal("name survived revocation", err)
	}
	ack := func(c api.VaultChange) api.VaultApply {
		t.Helper()
		ticket, err := s.Review(actor, api.VaultReview{Change: c})
		if err != nil || ticket.Token == "" {
			t.Fatal(c.Action, err)
		}
		return api.VaultApply{Change: c, Token: ticket.Token}
	}
	withdrawal := ack(api.VaultChange{Action: "withdraw", ID: v.ID, Revision: v.Revision, ReferenceID: refs[0].ReferenceID})
	wrong := withdrawal
	wrong.Change.ReferenceID = refs[1].ReferenceID
	if _, err := s.Apply(actor, wrong); !errors.Is(err, access.ErrConflict) {
		t.Fatal("substituted reference", err)
	}
	rotate := api.VaultChange{Action: "rotate", ID: v.ID, Revision: v.Revision}
	if ticket, err := s.Review(actor, api.VaultReview{Change: rotate, Value: rand.Text()}); err == nil || ticket.Token != "" {
		t.Fatal("rotation without identity")
	}
	if _, err := s.Apply(actor, api.VaultApply{Change: rotate, Token: withdrawal.Token, Value: rand.Text()}); err == nil {
		t.Fatal("reused withdrawal to rotate")
	}
	v, err = s.Apply(actor, withdrawal)
	if err != nil || !errors.Is(s.Probe(user, refs[0].VaultUse), access.ErrDenied) || s.Probe(user, refs[1].VaultUse) != nil {
		t.Fatal("withdrawal did not isolate the selected reference", err)
	}
	count("impact.consume", "vault.withdraw", 1)
	count("confirmation.issue", "vault.withdraw", 0)
	pause := ack(api.VaultChange{Action: "pause", ID: v.ID, Revision: v.Revision})
	if _, err := s.Apply(actor, api.VaultApply{Change: pause.Change}); err == nil {
		t.Fatal("paused without acknowledgment")
	}
	if err := h.s.Withdraw(h.admin, withdraw(authority)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(actor, pause); !errors.Is(err, access.ErrDenied) || s.Probe(user, refs[1].VaultUse) != nil {
		t.Fatal("revoked manager paused credential", err)
	}
}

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
		in := api.VaultReview{Change: c, Value: value}
		if c.Action != "pause" && c.Action != "withdraw" {
			in.Proof = operatorProof()
		}
		ticket, err := s.Review(manager, in)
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
	rotate := review(change("rotate"), next)
	changed = rotate
	changed.Value = first
	if _, err := s.Apply(manager, changed); !errors.Is(err, access.ErrConflict) {
		t.Fatal("rotation value substitution", err)
	}
	v = apply(rotate)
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
