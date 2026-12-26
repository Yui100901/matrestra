package host

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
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
