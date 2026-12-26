package host

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestProductDirectSaveConcurrencyAndAudit(t *testing.T) {
	h := softwareFixture(t)
	// Two requests with no preview or ticket race for one name or revision.
	saveOnce := func(c api.ProductChange) api.Product {
		t.Helper()
		type result struct {
			product api.Product
			err     error
		}
		done := make(chan result, 2)
		for range 2 {
			go func() {
				p, err := h.products.Apply(h.manager, api.ApplyProduct{Change: c})
				done <- result{p, err}
			}()
		}
		ok, conflict := <-done, <-done
		if ok.err != nil {
			ok, conflict = conflict, ok
		}
		if ok.err != nil || ok.product.ID == "" || ok.product.Revision != c.Revision+1 ||
			!errors.Is(conflict.err, access.ErrConflict) || conflict.product.ID != "" {
			t.Fatal(c.Action, ok.err, conflict.err)
		}
		return ok.product
	}
	create := api.ProductChange{Action: "create", Name: "并发建档"}
	p := saveOnce(create)
	if _, err := h.products.Preview(h.manager, create); !errors.Is(err, access.ErrConflict) {
		t.Fatal("duplicate name in preview", err)
	}
	p = saveOnce(api.ProductChange{Action: "rename", ID: p.ID, Revision: p.Revision, Name: "新名称"})
	p = saveOnce(api.ProductChange{Action: "draft", ID: p.ID, Revision: p.Revision, Label: "1.0"})
	d := h.details(t, p)
	if len(d.Releases) != 1 || d.Releases[0].State != "draft" || d.Releases[0].PublishedAt != 0 || d.Releases[0].ScheduledAt != 0 {
		t.Fatal("draft published or scheduled")
	}
	for action, target := range map[string]string{"create": p.ID, "rename": p.ID, "draft": d.Releases[0].ID} {
		var n int
		err := h.db.Read().QueryRowContext(t.Context(), `SELECT count(*) FROM audit_records
 WHERE space_id=? AND subject=? AND action=? AND target=? AND outcome='ok'`, h.space, h.binding.MemberID, "products."+action, target).Scan(&n)
		if err != nil || n != 1 {
			t.Fatal("audit", action, n, err)
		}
	}
	for _, c := range []api.ProductChange{
		{Action: "rename", ID: p.ID, Revision: 1, Name: "旧修订"},
		{Action: "draft", ID: p.ID, Revision: 1, Label: "旧修订"},
		{Action: "draft", ID: p.ID, Revision: p.Revision, Label: "1.0"},
	} {
		if _, err := h.products.Apply(h.manager, api.ApplyProduct{Change: c}); !errors.Is(err, access.ErrConflict) {
			t.Fatal("stale or duplicate", c.Action, err)
		}
	}
	for _, c := range []api.ProductChange{
		{Action: "pause"}, {Action: "policy", Features: sampleFeatures()},
		{Action: "publish", ReleaseID: d.Releases[0].ID},
		{Action: "schedule", ReleaseID: d.Releases[0].ID, ScheduledAt: h.now.Add(time.Hour).UnixMilli()},
	} {
		c.ID, c.Revision = p.ID, p.Revision
		if _, err := h.products.Apply(h.manager, api.ApplyProduct{Change: c}); !errors.Is(err, access.ErrDenied) {
			t.Fatal("missing proof despite empty installation list", c.Action, err)
		}
	}
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `CREATE TRIGGER reject_draft BEFORE INSERT ON audit_records
 WHEN NEW.action='products.draft' BEGIN SELECT RAISE(ABORT,'injected'); END;`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	next := api.ProductChange{Action: "draft", ID: p.ID, Revision: p.Revision, Label: "2.0"}
	if _, err := h.products.Apply(h.manager, api.ApplyProduct{Change: next}); err == nil {
		t.Fatal("audit failure ignored")
	}
	if got := h.details(t, p); got.Product.Revision != 3 || got.Product.Name != "新名称" || len(got.Releases) != 1 || got.Releases[0] != d.Releases[0] {
		t.Fatal("partial or unauthorized write")
	}
}

func TestProductDirectSaveValidationAndSession(t *testing.T) {
	h := softwareFixture(t)
	for _, c := range []api.ProductChange{
		{Action: "create"}, {Action: "create", Name: "  "}, {Action: "create", Name: " 名称"},
		{Action: "create", Name: strings.Repeat("字", 81)}, {Action: "create", Name: "控\n制"},
		{Action: "create", Name: "产品", ID: "supplied"}, {Action: "create", Name: "产品", Revision: 1},
		{Action: "create", Name: "产品", Features: sampleFeatures()}, {Action: "create", Name: "产品", Grace: true},
		{Action: "rename", Name: "产品", ID: "x", Revision: 1, DeviceID: "d"},
		{Action: "draft", Label: "版本", ID: "x", Revision: 1, ReleaseID: "x"},
		{Action: "draft", Label: "版本", ID: "x", Revision: 1, ScheduledAt: h.now.Add(time.Hour).UnixMilli()},
	} {
		if _, err := h.products.Apply(h.manager, api.ApplyProduct{Change: c}); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("malformed ordinary change", c.Action, err)
		}
	}
	save := api.ApplyProduct{Change: api.ProductChange{Action: "create", Name: "产品"}}
	if _, err := h.products.Preview(h.manager, save.Change); err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(24 * time.Hour)
	if _, err := h.products.Apply(h.manager, save); !errors.Is(err, access.ErrSession) {
		t.Fatal("expired session", err)
	}
	var n int
	if err := h.db.Read().QueryRowContext(t.Context(), "SELECT count(*) FROM product_registry").Scan(&n); err != nil || n != 0 {
		t.Fatal("unexpected product", n, err)
	}
}

func TestProductDirectSaveLegacyTicket(t *testing.T) {
	h := softwareFixture(t)
	c := api.ProductChange{Action: "create", Name: "旧客户端"}
	ticket, err := h.products.Review(h.manager, api.ProductReview{Change: c, Proof: operatorProof()})
	if err != nil || ticket.Token == "" {
		t.Fatal("legacy review", err)
	}
	cmd := api.ApplyProduct{Change: c, Token: ticket.Token}
	tampered := cmd
	tampered.Change.Name = "其他名称"
	if _, err := h.products.Apply(h.manager, tampered); !errors.Is(err, access.ErrConflict) {
		t.Fatal("ticket substitution", err)
	}
	p, err := h.products.Apply(h.manager, cmd)
	if err != nil {
		t.Fatal("legacy apply", err)
	}
	// Release the original name so uniqueness cannot hide a replay.
	rename := api.ProductChange{Action: "rename", ID: p.ID, Revision: p.Revision, Name: "已改名"}
	if _, err := h.products.Apply(h.manager, api.ApplyProduct{Change: rename}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.products.Apply(h.manager, cmd); !errors.Is(err, access.ErrDenied) {
		t.Fatal("consumed ticket reused", err)
	}
	if _, err := h.products.Apply(h.manager, api.ApplyProduct{Change: c}); err != nil {
		t.Fatal("released name", err)
	}
	rename.Revision++
	rename.Name = c.Name
	if _, err := h.products.Apply(h.manager, api.ApplyProduct{Change: rename}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("rename to occupied product", err)
	}
}

func TestProductImpactDoesNotGrantFeatures(t *testing.T) {
	h := softwareFixture(t)
	p := h.product(t, "受控权益")
	set := func(features []api.ProductFeature) api.ProductChange {
		return api.ProductChange{Action: "policy", ID: p.ID, Revision: p.Revision, Features: features}
	}
	change := set(sampleFeatures())
	preview, err := h.products.Preview(h.manager, change)
	if err != nil || !preview.RequiresProof {
		t.Fatal("grant without proof", err)
	}
	if ticket, err := h.products.Review(h.manager, api.ProductReview{Change: change}); err == nil || ticket.Token != "" {
		t.Fatal("issued grant without proof")
	}
	p = h.submit(t, p, change)
	remove := set([]api.ProductFeature{})
	preview, err = h.products.Preview(h.manager, remove)
	if err != nil || preview.RequiresProof {
		t.Fatal("restriction requires proof", err)
	}
	ack, err := h.products.Review(h.manager, api.ProductReview{Change: remove})
	if err != nil || ack.Token == "" {
		t.Fatal("issue", err)
	}
	grant := set(sampleFeatures())
	grant.Features[1].SeatMode = "binding"
	if _, err := h.products.Apply(h.manager, api.ApplyProduct{Change: grant, Token: ack.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("applied weaker policy without proof", err)
	}
	if _, err := h.products.Apply(h.manager, api.ApplyProduct{Change: remove}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("removed rights without acknowledgement", err)
	}
	out, err := h.products.Apply(h.manager, api.ApplyProduct{Change: remove, Token: ack.Token})
	if err != nil || out.Revision != p.Revision+1 || len(out.Features) != 0 {
		t.Fatal("restriction failed", err)
	}
	if _, err := h.products.Apply(h.manager, api.ApplyProduct{Change: remove, Token: ack.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("replayed restriction", err)
	}
}

func TestProductMinimumShowsLostAndRestoredInstallations(t *testing.T) {
	h := softwareFixture(t)
	device := h.issue(t, false).invite.Device.ID
	p, prior := h.release(t, h.product(t, "版本门槛"), "v1")
	p, i := h.install(t, p, prior, device)
	p, next := h.release(t, p, "v2")
	change := api.ProductChange{Action: "minimum", ID: p.ID, Revision: p.Revision, ReleaseID: next}
	impact, err := h.products.Preview(h.manager, change)
	if err != nil || len(impact.Affected) != 1 || impact.Affected[0] != i.ID || len(impact.Restored) != 0 {
		t.Fatal("loss", err)
	}
	p = h.submit(t, p, change)
	change.ReleaseID, change.Revision = "", p.Revision
	impact, err = h.products.Preview(h.manager, change)
	if err != nil || len(impact.Affected) != 0 || len(impact.Restored) != 1 || impact.Restored[0] != i.ID {
		t.Fatal("restoration", err)
	}
}

func TestProductEnrollmentSeparatesPublicationFromGrant(t *testing.T) {
	h := softwareFixture(t)
	if err := h.s.ConfigureAuthenticator(h.keyFor(t, app.AuthenticatorKey)); err != nil {
		t.Fatal(err)
	}
	factor, err := h.s.BeginAuthenticator(h.manager, operatorProof())
	if err != nil {
		t.Fatal(err)
	}
	code := func() string {
		t.Helper()
		v, err := totp.GenerateCode(factor.Secret, h.now)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if err := h.s.EnableAuthenticator(h.manager, api.ActivateAuthenticator{Code: code()}); err != nil {
		t.Fatal(err)
	}
	p, release := h.draft(t, h.product(t, "启用动态码"), "1.0")
	// No new code exists in this time step. Both ordinary saves and impact
	// confirmations must still work and cannot consume a future code.
	p = h.submit(t, p, api.ProductChange{Action: "publish", ReleaseID: release})
	p = h.submit(t, p, api.ProductChange{Action: "pause"})
	p = h.submit(t, p, api.ProductChange{Action: "resume"})
	change := api.ProductChange{Action: "policy", ID: p.ID, Revision: p.Revision, Features: sampleFeatures()}
	review := api.ProductReview{Change: change, Proof: operatorProof()}
	if ticket, err := h.products.Review(h.manager, review); !errors.Is(err, access.ErrDenied) || ticket.Token != "" {
		t.Fatal("grant without code", err)
	}
	h.now = h.now.Add(30 * time.Second)
	review.Proof.Code = code()
	ticket, err := h.products.Review(h.manager, review)
	if err != nil {
		t.Fatal("grant", err)
	}
	if another, err := h.products.Review(h.manager, review); !errors.Is(err, access.ErrDenied) || another.Token != "" {
		t.Fatal("reused code", err)
	}
	tampered := change
	tampered.Grace = true
	if _, err := h.products.Apply(h.manager, api.ApplyProduct{Change: tampered, Token: ticket.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("changed commercial terms", err)
	}
	input := api.ApplyProduct{Change: change, Token: ticket.Token}
	out, err := h.products.Apply(h.manager, input)
	if err != nil || out.Grace || len(out.Features) != len(change.Features) {
		t.Fatal("approved policy", err)
	}
	if _, err := h.products.Apply(h.manager, input); !errors.Is(err, access.ErrConflict) {
		t.Fatal("replayed policy", err)
	}
}

func TestProductReleaseStateBlocksBeforeReview(t *testing.T) {
	h := softwareFixture(t)
	p, v := h.draft(t, h.product(t, "发布边界"), "1.0")
	block := func(c api.ProductChange) {
		t.Helper()
		c.ID, c.Revision, c.ReleaseID = p.ID, p.Revision, v
		ticket, err := h.products.Review(h.manager, api.ProductReview{Change: c})
		if !errors.Is(err, access.ErrConflict) || ticket.Token != "" {
			t.Fatal("invalid release transition", c.Action, err)
		}
	}
	block(api.ProductChange{Action: "schedule", ScheduledAt: h.now.Add(-time.Second).UnixMilli()})
	block(api.ProductChange{Action: "restore"})
	p = h.submit(t, p, api.ProductChange{Action: "schedule", ReleaseID: v, ScheduledAt: h.now.Add(time.Minute).UnixMilli()})
	p = h.submit(t, p, api.ProductChange{Action: "publish", ReleaseID: v})
	block(api.ProductChange{Action: "cancel"})
	block(api.ProductChange{Action: "publish"})
	p = h.submit(t, p, api.ProductChange{Action: "deprecate", ReleaseID: v})
	block(api.ProductChange{Action: "restore"})
}
