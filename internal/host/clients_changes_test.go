//go:build iot || rooms || flows || complete

package host

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestClientDirectRegistrationAndAudit(t *testing.T) {
	h := withClients(roomFixture(t, nil, clientRights()...))
	reg := publicRegistration()
	change := registerClient(reg)
	_, reader, _ := h.operator(t, "reader", "clients.read")
	if _, err := h.registry.Apply(reader, api.ClientApply{Change: change}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("read-only registration", err)
	}
	for _, bad := range []api.ClientChange{
		registerClient(api.ClientRegistration{Kind: "public", RedirectURI: reg.RedirectURI, Name: "   "}),
		registerClient(api.ClientRegistration{Kind: "public", RedirectURI: "http://example.org", Name: reg.Name}),
		{Action: "register", Registration: &reg, Revision: 1},
		{Action: "register", Registration: &reg, AppID: "extra"},
		{Action: "register", Registration: &reg, Scope: &api.ClientScope{}},
		{Action: "register", Registration: &reg, GrantID: "extra"},
	} {
		if _, err := h.registry.Apply(h.ctx, api.ClientApply{Change: bad}); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("invalid registration", err)
		}
	}
	if _, err := h.registry.Apply(h.ctx, api.ClientApply{Change: change, Token: "forged"}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("ignored supplied ticket", err)
	}
	type result struct {
		out api.ClientResult
		err error
	}
	done := make(chan result, 2)
	for range cap(done) {
		go func() {
			out, err := h.registry.Apply(h.ctx, api.ClientApply{Change: change})
			done <- result{out, err}
		}()
	}
	saved, duplicate := <-done, <-done
	if saved.err != nil {
		saved, duplicate = duplicate, saved
	}
	app := saved.out.Application
	if saved.err != nil || app.ID == "" || app.Enabled || app.HasKey || app.KeyVersion != 0 || app.Revision != 1 ||
		saved.out.Secret != "" || saved.out.Grant != nil || !errors.Is(duplicate.err, access.ErrConflict) || duplicate.out.Application.ID != "" {
		t.Fatal("registration lifecycle", saved.err, duplicate.err)
	}
	var count int
	if err := h.db.Read().QueryRowContext(t.Context(), `SELECT count(*) FROM audit_records
 WHERE action='clients.register' AND outcome='ok' AND target=? AND subject=?`, app.ID, h.binding.MemberID).Scan(&count); err != nil || count != 1 {
		t.Fatal("registration audit", count, err)
	}
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `CREATE TRIGGER reject_registration BEFORE INSERT ON audit_records
 WHEN NEW.action='clients.register' BEGIN SELECT RAISE(ABORT,'injected'); END;`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	reg.Name = "新应用"
	if _, err := h.registry.Apply(h.ctx, api.ClientApply{Change: registerClient(reg)}); err == nil {
		t.Fatal("audit failure ignored")
	}
	if list, err := h.registry.List(h.ctx, api.ClientQuery{}); err != nil || len(list.Apps) != 1 || list.Apps[0] != app {
		t.Fatal("registration was not atomic", err)
	}
}

func TestClientLegacyRegistrationAndImpactBoundaries(t *testing.T) {
	h := withClients(roomFixture(t, nil, clientRights()...))
	p := publicRegistration()
	_, legacy := h.previewClient(t, registerClient(p))
	p.Name = "同回调的另一应用"
	other := api.ClientApply{Change: registerClient(p), Token: legacy.Token}
	if _, err := h.registry.Apply(h.ctx, other); !errors.Is(err, access.ErrConflict) {
		t.Fatal("ticket used for another registration", err)
	}
	out, err := h.registry.Apply(h.ctx, legacy)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(legacy.Token))
	var count int
	if err := h.db.Read().QueryRowContext(t.Context(), "SELECT count(*) FROM iam_confirmations WHERE token_hash=?", digest[:]).Scan(&count); err != nil || count != 0 {
		t.Fatal("legacy registration did not consume ticket", err)
	}
	other.Token = ""
	second, err := h.registry.Apply(h.ctx, other)
	if err != nil {
		t.Fatal("separate app with shared callback", err)
	}
	twin := out.Application.Registration
	twin.RedirectURI = "com.example.lobby:/callback"
	sameName, err := h.registry.Apply(h.ctx, api.ClientApply{Change: registerClient(twin)})
	if err != nil || sameName.Application.ID == out.Application.ID {
		t.Fatal("same display name with a different callback", err)
	}
	enable := appChange(out.Application, "enable")
	if _, err := h.registry.Apply(h.ctx, api.ClientApply{Change: enable}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unconfirmed enable", err)
	}
	_, first := h.previewClient(t, enable)
	_, stale := h.previewClient(t, enable)
	if _, err := h.registry.Apply(h.ctx, api.ClientApply{Change: appChange(second.Application, "enable"), Token: first.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("impact applied to another application", err)
	}
	active, err := h.registry.Apply(h.ctx, first)
	if err != nil || !active.Application.Enabled || active.Application.Revision != 2 || active.Grant != nil || active.Secret != "" {
		t.Fatal("enable changed scope or issued credential", err)
	}
	if _, err := h.registry.Apply(h.ctx, stale); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale revision", err)
	}
	m, _ := h.machine(t)
	registered, err := h.registry.Apply(h.ctx, api.ClientApply{Change: registerClient(api.ClientRegistration{Name: "终端", Kind: "machine", MachineID: m.ID})})
	if err != nil || registered.Application.HasKey || registered.Secret != "" || registered.Application.Enabled {
		t.Fatal("machine direct registration", err)
	}
	rotate := appChange(registered.Application, "rotate")
	_, disable := h.previewClient(t, appChange(active.Application, "disable"))
	if tkt, err := h.registry.Review(h.ctx, api.ClientReview{Change: rotate}); !errors.Is(err, access.ErrDenied) || tkt.Token != "" {
		t.Fatal("rotation without identity", err)
	}
	for _, token := range []string{"", disable.Token} {
		if result, err := h.registry.Apply(h.ctx, api.ClientApply{Change: rotate, Token: token}); err == nil || result.Secret != "" {
			t.Fatal("rotation via impact", err)
		}
	}
	if err := h.s.Withdraw(h.admin, withdraw(h.binding)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.registry.Apply(h.ctx, disable); !errors.Is(err, access.ErrDenied) {
		t.Fatal("withdrawn manager", err)
	}
	p.Name = "无权登记"
	if _, err := h.registry.Apply(h.ctx, api.ClientApply{Change: registerClient(p)}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("withdrawn creator", err)
	}
	h.now = h.now.Add(24 * time.Hour)
	if _, err := h.registry.Apply(h.ctx, api.ClientApply{Change: registerClient(p)}); !errors.Is(err, access.ErrSession) {
		t.Fatal("expired session", err)
	}
}
