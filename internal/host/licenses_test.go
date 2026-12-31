package host

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	devices "github.com/Yui100901/matrestra/internal/modules/identity/app"
	"github.com/Yui100901/matrestra/internal/modules/licenses"
	commercial "github.com/Yui100901/matrestra/internal/modules/licenses/app"
	products "github.com/Yui100901/matrestra/internal/modules/products/app"
	scope "github.com/Yui100901/matrestra/internal/modules/products/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

type licenseLab struct {
	*softwareLab
	licensing *commercial.Service
	seller    context.Context
	productA  api.Product
	releaseA  string
}

func licenseFixture(t *testing.T, extra ...module.Bundle) *licenseLab {
	t.Helper()
	h := softwareFixture(t, append([]module.Bundle{licenses.Bundle}, extra...)...)
	_, seller, _ := h.operator(t, "issuer", "licenses.read", "licenses.issue", "licenses.renew", "licenses.shorten", "licenses.revoke", "licenses.ban", "licenses.archive", "licenses.cleanup", "licenses.transfer", "licenses.limits")
	p, v := h.release(t, h.product(t, "授权产品"), "2.0")
	p = h.submit(t, p, api.ProductChange{Action: "policy", Features: sampleFeatures()})
	lab := &licenseLab{h, nil, seller, p, v}
	lab.attachLicense(t)
	return lab
}
func (h *licenseLab) attachLicense(t *testing.T) {
	t.Helper()
	var err error
	h.licensing, err = commercial.New(h.runtime(), commercial.Providers{Product: products.Product, Installation: products.Installation, Device: devices.Record, Supported: h.products.Supported, ResolveSoftware: h.products.ResolveSoftware}, h.keyFor(t, commercial.KeyPurpose))
	if err != nil {
		t.Fatal(err)
	}
}
func (h *licenseLab) issueChange(count int) api.LicenseChange {
	return api.LicenseChange{Action: "issue", ProductID: h.productA.ID, RequestID: rand.Text(), Count: count,
		Terms: &api.LicenseTerms{DurationSeconds: 3600, BindingLimit: 3, SeatLimit: 2, Entitlements: []string{"pro"}}}
}
func (h *licenseLab) command(t *testing.T, actor context.Context, c api.LicenseChange) api.ApplyLicense {
	t.Helper()
	if _, err := h.licensing.Preview(actor, c); err != nil {
		t.Fatal("preview", c.Action, err)
	}
	review := api.LicenseReview{Change: c}
	if c.Action == "issue" {
		review.Proof = operatorProof()
	}
	ticket, err := h.licensing.Review(actor, review)
	if err != nil {
		t.Fatal("review", c.Action, err)
	}
	return api.ApplyLicense{Change: c, Token: ticket.Token}
}
func (h *licenseLab) writeLicense(t *testing.T, c api.LicenseChange) api.LicenseResult {
	t.Helper()
	out, err := h.licensing.Apply(h.seller, h.command(t, h.seller, c))
	if err != nil || out.Repeated || len(out.IDs) == 0 {
		t.Fatal("apply", c.Action, err)
	}
	return out
}
func (h *licenseLab) license(t *testing.T, id string) api.License {
	t.Helper()
	out, err := h.licensing.Detail(h.seller, api.LicenseRef{ProductID: h.productA.ID, ID: id})
	if err != nil {
		t.Fatal("detail", err)
	}
	return out.License
}
func changeLicense(v api.License, action string, seconds int64) api.LicenseChange {
	return api.LicenseChange{Action: action, ProductID: v.ProductID, RequestID: rand.Text(), ID: v.ID, Revision: v.Revision, Seconds: seconds}
}
func (h *licenseLab) alter(t *testing.T, v api.License, action string, seconds int64) api.License {
	t.Helper()
	h.writeLicense(t, changeLicense(v, action, seconds))
	return h.license(t, v.ID)
}

func (h *licenseLab) cleanSnapshot(t *testing.T, secrets []api.IssuedKey) {
	t.Helper()
	var schemas []store.Schema
	for _, b := range h.bundles {
		d, err := module.Parse(b.Manifest)
		if err != nil {
			t.Fatal(err)
		}
		schemas = append(schemas, store.Schema{Definition: d, Files: b.Migrations})
	}
	dir := filepath.Join(t.TempDir(), "snapshot")
	if err := h.db.Backup(t.Context(), dir, h.key, schemas, store.Settings{Listen: "127.0.0.1:7331"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, store.DatabaseFile))
	if err != nil || len(data) == 0 {
		t.Fatal("missing backup", err)
	}
	for _, s := range secrets {
		if bytes.Contains(data, []byte(s.Key)) {
			t.Fatal("key in backup or audit")
		}
	}
}
func TestLicenseBatchOneDisplayAndArchive(t *testing.T) {
	h := licenseFixture(t)
	c := h.issueChange(3)
	cmd := h.command(t, h.seller, c)
	r, err := h.licensing.Apply(h.seller, cmd)
	if err != nil || len(r.Keys) != 3 || len(r.IDs) != 3 {
		t.Fatal("batch", err)
	}
	replay, err := h.licensing.Apply(h.seller, cmd)
	if err != nil || !replay.Repeated || len(replay.Keys) != 0 || len(replay.IDs) != 3 {
		t.Fatal("issuance replay", err)
	}
	q := api.LicenseQuery{ProductID: c.ProductID, Limit: 10}
	list, err := h.licensing.Search(h.seller, q)
	if err != nil || list.Total != 3 || len(list.Items) != 3 {
		t.Fatal("count", err)
	}
	data, _ := json.Marshal(list)
	seen := map[string]bool{}
	for idx, s := range r.Keys {
		if s.ID != r.IDs[idx] || seen[s.Key] || len(s.Key) < 40 || bytes.Contains(data, []byte(s.Key)) {
			t.Fatal("invalid key or list exposure")
		}
		seen[s.Key] = true
		d, err := h.licensing.Detail(h.seller, api.LicenseRef{ProductID: c.ProductID, ID: s.ID})
		raw, _ := json.Marshal(d)
		if err != nil || bytes.Contains(raw, []byte(s.Key)) || d.License.Hint != s.Key[len(s.Key)-6:] || d.License.KeyVersion != 1 ||
			d.License.State != "inactive" || d.License.ExpiresAt != 0 || len(d.Events) != 1 {
			t.Fatal("detail exposure or active", err)
		}
	}
	h.cleanSnapshot(t, r.Keys)
	v := h.license(t, r.IDs[0])
	if _, err := h.licensing.Preview(h.seller, changeLicense(v, "archive", 0)); !errors.Is(err, access.ErrConflict) {
		t.Fatal("archived usable key", err)
	}
	v = h.alter(t, v, "revoke", 0)
	v = h.alter(t, v, "archive", 0)
	events := api.LicenseHistoryQuery{LicenseRef: api.LicenseRef{ID: v.ID, ProductID: v.ProductID}, Limit: 1}
	history, err := h.licensing.History(h.seller, events)
	if err != nil || len(history.Events) != 1 || history.Events[0].Action != "licenses.archive" || history.Next != v.Revision {
		t.Fatal("archive history", history, err)
	}
	for _, bad := range []api.LicenseHistoryQuery{
		{LicenseRef: events.LicenseRef}, {LicenseRef: events.LicenseRef, Limit: 101},
		{LicenseRef: events.LicenseRef, Limit: 1, Before: -1}, {LicenseRef: events.LicenseRef, Limit: 1, Action: "issue"},
	} {
		if got, err := h.licensing.History(h.seller, bad); !errors.Is(err, access.ErrInvalid) || len(got.Events) != 0 {
			t.Fatal("invalid history request", got, err)
		}
	}
	wrong := events
	wrong.ProductID = h.product(t, "other history").ID
	if got, err := h.licensing.History(h.seller, wrong); !errors.Is(err, access.ErrDenied) || len(got.Events) != 0 {
		t.Fatal("mismatched product", got, err)
	}
	q.Match, q.Archived = v.Hint, true
	if items, err := h.licensing.Search(h.seller, q); err != nil || items.Total != 1 {
		t.Fatal("archived hint", err)
	}
	v = h.alter(t, v, "unarchive", 0)
	if v.State != "revoked" || v.ArchivedAt != 0 {
		t.Fatal("unarchive restored rights")
	}
	v = h.alter(t, v, "archive", 0)
	purge := changeLicense(v, "cleanup", 0)
	purge.Before = v.ArchivedAt
	if _, err := h.licensing.Preview(h.seller, purge); !errors.Is(err, access.ErrConflict) {
		t.Fatal("cutoff inclusive", err)
	}
	h.now = h.now.Add(time.Second)
	purge.Before = h.now.UnixMilli()
	h.writeLicense(t, purge)
	if _, err := h.licensing.Detail(h.seller, api.LicenseRef{ProductID: v.ProductID, ID: v.ID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("cleaned record usable")
	}
	if gone, err := h.licensing.History(h.seller, events); !errors.Is(err, access.ErrDenied) || len(gone.Events) != 0 || gone.Next != 0 {
		t.Fatal("cleaned history usable", gone, err)
	}
	var gone bool
	if err := h.db.Read().QueryRowContext(t.Context(), `SELECT digest IS NULL AND hint='' AND status='cleaned' AND
 (SELECT count(*) FROM license_events WHERE license_id=license_registry.id)=6 FROM license_registry WHERE id=?`, v.ID).Scan(&gone); err != nil || !gone {
		t.Fatal("cleanup or history", err)
	}
}
func TestLicenseTermRetriesAndOperatorScope(t *testing.T) {
	h := licenseFixture(t)
	result := h.writeLicense(t, h.issueChange(1))
	first := h.license(t, result.IDs[0])
	person, actor := h.account(t, "renewal")
	binding := h.bind(t, person, h.builtin(t, "license_operator"), scope.Scope(first.ProductID))
	for _, action := range []string{"shorten", "revoke", "ban", "archive"} {
		c := changeLicense(first, action, 0)
		if action == "shorten" {
			c.Seconds = 1
		}
		if _, err := h.licensing.Preview(actor, c); !errors.Is(err, access.ErrDenied) {
			t.Fatal("operator overreach", action, err)
		}
	}
	other := h.product(t, "产品 B")
	other = h.submit(t, other, api.ProductChange{Action: "policy", Features: sampleFeatures()})
	hidden := h.issueChange(2)
	hidden.ProductID = other.ID
	h.now = h.now.Add(time.Minute)
	h.writeLicense(t, hidden)
	all := api.LicenseQuery{AllProducts: true, Limit: 1}
	if page, err := h.licensing.Search(actor, all); err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != first.ID {
		t.Fatal("invisible product displaced the authorized license", page, err)
	}
	if page, err := h.licensing.Search(h.seller, all); err != nil || page.Total != 3 || len(page.Items) != 1 || page.Items[0].ProductID != other.ID {
		t.Fatal("authorized products", page, err)
	}
	if _, err := h.licensing.Search(actor, api.LicenseQuery{AllProducts: true, ProductID: first.ProductID, Limit: 1}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("ambiguous scope", err)
	}
	if _, err := h.licensing.Search(actor, api.LicenseQuery{ProductID: other.ID, Limit: 10}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("cross product count", err)
	}
	c := changeLicense(first, "renew", 7200)
	cmd := h.command(t, actor, c)
	var group sync.WaitGroup
	replies := make(chan api.LicenseResult, 6)
	for range 6 {
		group.Go(func() {
			r, err := h.licensing.Apply(actor, cmd)
			if err != nil {
				t.Error("duplicate renewal", err)
			}
			replies <- r
		})
	}
	group.Wait()
	close(replies)
	fresh := 0
	for r := range replies {
		if !r.Repeated {
			fresh++
		}
		if r.Revision != 2 {
			t.Fatal("wrong replay revision")
		}
	}
	if fresh != 1 {
		t.Fatal("effect count", fresh)
	}
	tampered := cmd
	tampered.Change.Seconds = 1
	if _, err := h.licensing.Apply(actor, tampered); !errors.Is(err, access.ErrConflict) {
		t.Fatal("request key changed parameters", err)
	}
	c.RequestID = rand.Text()
	if _, err := h.licensing.Preview(actor, c); !errors.Is(err, access.ErrConflict) {
		t.Fatal("accepted stale revision")
	}
	v := h.license(t, first.ID)
	if v.Terms.DurationSeconds != 10800 || v.ExpiresAt != 0 || v.Revision != 2 {
		t.Fatal("unexpected renewal")
	}
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.licensing.Apply(actor, cmd); !errors.Is(err, access.ErrDenied) {
		t.Fatal("receipt after revocation", err)
	}
	if _, err := h.licensing.Search(actor, all); !errors.Is(err, access.ErrDenied) {
		t.Fatal("list after revocation", err)
	}
	v = h.alter(t, v, "shorten", 86400)
	if v.Terms.DurationSeconds != 0 || v.State != "inactive" {
		t.Fatal("negative term")
	}
}
func TestLicenseBatchBoundaryAndRestartReceipt(t *testing.T) {
	h := licenseFixture(t)
	cmd := h.command(t, h.seller, h.issueChange(1000))
	result, err := h.licensing.Apply(h.seller, cmd)
	if err != nil || len(result.Keys) != 1000 || len(result.IDs) != 1000 {
		t.Fatal("maximum batch", err)
	}
	h.reopen()
	h.s = newAccounts(t, h.lab)
	h.attach()
	h.attachLicense(t)
	replay, err := h.licensing.Apply(h.seller, cmd)
	if err != nil || !replay.Repeated || len(replay.Keys) != 0 || len(replay.IDs) != 1000 {
		t.Fatal("restart receipt", err)
	}
	q := api.LicenseQuery{ProductID: h.productA.ID, State: "inactive", Offset: 995, Limit: 10}
	if page, err := h.licensing.Search(h.seller, q); err != nil || page.Total != 1000 || len(page.Items) != 5 {
		t.Fatal("unexpected page count", err)
	}
}

func TestLicenseNoPartialIssuance(t *testing.T) {
	h := licenseFixture(t)
	cmd := h.command(t, h.seller, h.issueChange(3))
	exec := func(query string) {
		if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error { _, err := tx.ExecContext(ctx, query); return err }); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TRIGGER fail_batch BEFORE INSERT ON audit_records WHEN NEW.action='licenses.issue'
 AND (SELECT count(*) FROM license_registry)=2 BEGIN SELECT RAISE(ABORT,'injected'); END;`)
	if r, err := h.licensing.Apply(h.seller, cmd); err == nil || len(r.Keys) != 0 || len(r.IDs) != 0 {
		t.Fatal("partial keys")
	}
	var count int
	if err := h.db.Read().QueryRowContext(t.Context(), `SELECT (SELECT count(*) FROM license_registry)+(SELECT count(*) FROM license_events)+(SELECT count(*) FROM license_operations)`).Scan(&count); err != nil || count != 0 {
		t.Fatal("batch rollback", err)
	}
	exec("DROP TRIGGER fail_batch")
	if r, err := h.licensing.Apply(h.seller, cmd); err != nil || len(r.Keys) != 3 {
		t.Fatal("cannot retry", err)
	}
	for _, mutate := range []func(*api.LicenseChange){
		func(c *api.LicenseChange) { c.Count = 1001 }, func(c *api.LicenseChange) { c.Terms.SeatLimit = -1 },
		func(c *api.LicenseChange) { c.Terms.Entitlements = []string{"not_declared"} },
		func(c *api.LicenseChange) { c.Terms.Entitlements = []string{"pro", "pro"} },
		func(c *api.LicenseChange) { c.Terms.Entitlements = nil },
	} {
		c := h.issueChange(1)
		mutate(&c)
		if _, err := h.licensing.Preview(h.seller, c); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("invalid terms", err)
		}
	}
}
