package host

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	index "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	"github.com/Yui100901/matrestra/internal/modules/identity"
	devices "github.com/Yui100901/matrestra/internal/modules/identity/app"
	subjects "github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	inventory "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	"github.com/Yui100901/matrestra/internal/modules/products"
	software "github.com/Yui100901/matrestra/internal/modules/products/app"
	"github.com/Yui100901/matrestra/internal/modules/products/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type softwareLab struct {
	*deviceLab
	products *software.Service
	binding  api.Binding
}

func softwareFixture(t *testing.T, extras ...module.Bundle) *softwareLab {
	t.Helper()
	bundles := []module.Bundle{catalog.Bundle, nodes.Bundle, identity.Bundle, products.Bundle}
	h := featureFixture(t, append(bundles, extras...)...)
	_, ctx, b := h.operator(t, "publisher", "nodes.types", "nodes.define", "nodes.create", "nodes.read", "nodes.manage",
		"identity.read", "identity.enroll", "identity.approve", "identity.offline", "identity.rotate", "identity.ban", "identity.revoke",
		"products.create", "products.read", "products.publish", "products.policy", "products.install")
	inv := nodeService(h)
	n := addNode(t, inv, ctx, nodeType(t, inv, ctx, "终端"), "工作站")
	lab := &softwareLab{deviceLab: makeDeviceLab(t, h, ctx, n), binding: b}
	lab.attach()
	return lab
}
func (h *softwareLab) attach() {
	h.products = &software.Service{Runtime: h.runtime(), Providers: software.Providers{
		Device: devices.Record, Resolve: inventory.Resolve, Link: index.Link, Unlink: index.Unlink}}
}
func (h *softwareLab) submit(t *testing.T, p api.Product, c api.ProductChange) api.Product {
	t.Helper()
	c.ID, c.Revision = p.ID, p.Revision
	v, err := h.products.Preview(h.manager, c)
	if err != nil || v.NextRevision != c.Revision+1 {
		t.Fatal("preview", c.Action, err)
	}
	input := api.ApplyProduct{Change: c}
	if c.Action != "create" && c.Action != "rename" && c.Action != "draft" {
		review := api.ProductReview{Change: c}
		if v.RequiresProof {
			if c.Action != "policy" {
				t.Fatal("unexpected identity check", c.Action)
			}
			review.Proof = operatorProof()
		}
		ticket, err := h.products.Review(h.manager, review)
		if err != nil || ticket.Token == "" {
			t.Fatal("review", c.Action, err)
		}
		input.Token = ticket.Token
	}
	out, err := h.products.Apply(h.manager, input)
	if err != nil || out.ID == "" || out.Revision != v.NextRevision {
		t.Fatal("apply", c.Action, out.Revision, err)
	}
	return out
}
func (h *softwareLab) product(t *testing.T, name string) api.Product {
	t.Helper()
	return h.submit(t, api.Product{}, api.ProductChange{Action: "create", Name: name})
}
func (h *softwareLab) details(t *testing.T, p api.Product) api.ProductDetail {
	t.Helper()
	d, err := h.products.Detail(h.manager, api.ProductRef{ID: p.ID})
	if err != nil {
		t.Fatal(err)
	}
	return d
}
func (h *softwareLab) draft(t *testing.T, p api.Product, label string) (api.Product, string) {
	t.Helper()
	p = h.submit(t, p, api.ProductChange{Action: "draft", Label: label})
	for _, v := range h.details(t, p).Releases {
		if v.Label == label && v.State == "draft" {
			return p, v.ID
		}
	}
	t.Fatal("draft missing")
	return p, ""
}
func (h *softwareLab) release(t *testing.T, p api.Product, label string) (api.Product, string) {
	t.Helper()
	p, id := h.draft(t, p, label)
	return h.submit(t, p, api.ProductChange{Action: "publish", ReleaseID: id}), id
}
func (h *softwareLab) install(t *testing.T, p api.Product, v, device string) (api.Product, api.Installation) {
	t.Helper()
	p = h.submit(t, p, api.ProductChange{Action: "install", DeviceID: device, ReleaseID: v})
	for _, i := range h.details(t, p).Installations {
		if i.DeviceID == device && i.State == "active" {
			return p, i
		}
	}
	t.Fatal("installation missing")
	return p, api.Installation{}
}
func (h *softwareLab) record(t *testing.T, id string) subjects.Subject {
	t.Helper()
	var subject subjects.Subject
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		r, err := devices.Record(ctx, tx, h.space, id)
		subject = r.Subject
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return subject
}
func sampleFeatures() []api.ProductFeature {
	return []api.ProductFeature{
		{Key: "status", Label: "查看状态", Capability: 1, Access: "free"},
		{Key: "edit", Label: "本地编辑", Capability: 2, Access: "licensed", Entitlement: "pro", SeatMode: "seat", Local: true},
		{Key: "control", Label: "受限控制", Capability: 1, Access: "licensed", Entitlement: "control", SeatMode: "binding", HighRisk: true},
	}
}

func TestProductInstallChecksDisplayedDeviceAfterRename(t *testing.T) {
	h := softwareFixture(t)
	device := h.issue(t, false).invite.Device
	p, release := h.release(t, h.product(t, "测试产品"), "1.0")
	change := api.ProductChange{Action: "install", ID: p.ID, Revision: p.Revision, ReleaseID: release, DeviceID: device.ID}
	preview, err := h.products.Preview(h.manager, change)
	if err != nil || preview.DeviceName != h.node.Name || preview.DeviceNodeRevision != h.node.Revision || preview.RequiresProof {
		t.Fatal("device identity", preview, err)
	}
	ticket, err := h.products.Review(h.manager, api.ProductReview{Change: change})
	if err != nil {
		t.Fatal(err)
	}
	inv := nodeService(h.roleLab)
	old, err := inv.Detail(h.manager, api.NodeRef{ID: h.node.ID})
	if err != nil {
		t.Fatal(err)
	}
	edit := api.NodeChange{Action: "update", ID: old.ID, Revision: old.Revision, TypeID: old.TypeID, Version: old.Version, Endpoints: old.Endpoints, Name: "新工作站"}
	impact, err := inv.Preview(h.manager, edit)
	if err != nil {
		t.Fatal(err)
	}
	rename := api.SaveNode{Change: edit}
	if impact.RequiresConfirmation {
		approved, err := inv.Review(h.manager, api.NodeReview{Change: edit})
		if err != nil {
			t.Fatal(err)
		}
		rename.Token = approved.Token
	}
	if _, err := inv.Save(h.manager, rename); err != nil {
		t.Fatal(err)
	}
	if _, err := h.products.Apply(h.manager, api.ApplyProduct{Change: change, Token: ticket.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("old installation review accepted after rename", err)
	}
	latest, err := h.products.Preview(h.manager, change)
	if err != nil || latest.DeviceName != edit.Name || latest.DeviceNodeRevision <= preview.DeviceNodeRevision || len(h.details(t, p).Installations) != 0 {
		t.Fatal("recheck", latest, err)
	}
}

func TestProductReleaseAdmissionAndIsolation(t *testing.T) {
	h := softwareFixture(t)
	c := h.issue(t, false)
	id := c.invite.Device.ID
	p, v2 := h.release(t, h.product(t, "应用 A"), "2.0")
	p = h.submit(t, p, api.ProductChange{Action: "minimum", ReleaseID: v2})
	h.now = h.now.Add(time.Second)
	p, v19 := h.release(t, p, "1.9")
	p = h.submit(t, p, api.ProductChange{Action: "policy", Features: sampleFeatures()})
	p, draft := h.draft(t, p, "3.0")
	p, i := h.install(t, p, v19, id)
	b, vb := h.release(t, h.product(t, "应用 B"), "1.0")
	b, other := h.install(t, b, vb, id)
	if i.ID == other.ID || i.NodeID != other.NodeID {
		t.Fatal("product installation boundary")
	}
	d := h.record(t, id)
	check := func(enroll bool, v string, ok bool) {
		t.Helper()
		err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
			_, err := h.products.ResolveSoftware(ctx, tx, d, i.ID, v, enroll)
			return err
		})
		if ok && err != nil || !ok && !errors.Is(err, access.ErrDenied) {
			t.Fatal("gate", enroll, ok, err)
		}
	}
	check(true, v19, true)
	check(true, draft, false)
	check(true, vb, false)
	check(false, v19, false)
	p = h.submit(t, p, api.ProductChange{Action: "disable", ReleaseID: v19})
	check(true, v19, false)
	p = h.submit(t, p, api.ProductChange{Action: "restore", ReleaseID: v19})
	c.enroll(t)
	d = h.record(t, id)
	check(false, v19, false)
	c.connect(t)
	d = h.record(t, id)
	check(false, v19, true)
	check(false, draft, false)
	check(false, vb, false)
	grant := &contract.Grant{Space: d.Space, ProductID: p.ID, InstallationID: i.ID, DeviceID: id, Generation: d.Generation, KeyVersion: d.KeyVersion,
		ReleaseID: v19, InstallationRevision: i.Revision, Entitlements: []string{"pro"}, ExpiresAt: d.IdleUntil, SeatUntil: d.IdleUntil}
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		if err := h.products.Allow(ctx, tx, d, i.ID, v19, "status", 1, nil); err != nil {
			return err
		}
		for _, spec := range []struct {
			i   api.Installation
			key string
			cap int64
		}{
			{i, "status", 2}, {i, "unknown", 1}, {i, "edit", 2}, {other, "status", 1}, {other, "edit", 2},
		} {
			if !errors.Is(h.products.Allow(ctx, tx, d, spec.i.ID, spec.i.ReleaseID, spec.key, spec.cap, grant), access.ErrDenied) {
				return errors.New("unavailable module, unlisted or cross-product grant allowed")
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	member, reader := h.account(t, "scoped")
	h.bind(t, member, h.create(t, "产品 A", "products.read", "products.publish"), contract.Scope(p.ID))
	checkSummary := func(release string, installs int) {
		t.Helper()
		list, err := h.products.List(reader)
		if err != nil || len(list) != 1 || list[0].ID != p.ID || list[0].LatestPublished != release || list[0].ActiveInstallations != installs {
			t.Fatalf("product summaries: got %+v, %v", list, err)
		}
	}
	// 1.9 was published after 2.0. Draft 3.0 and another product must not win.
	checkSummary("1.9", 1)
	view, err := h.products.Detail(reader, api.ProductRef{ID: p.ID})
	if err != nil || len(view.Installations) != 1 || view.Installations[0].NodeID != "" || view.Installations[0].DeviceID != "" {
		t.Fatal("device scope leaked", err)
	}
	if _, err := h.products.Detail(reader, api.ProductRef{ID: b.ID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("other product", err)
	}
	for _, x := range []api.ProductChange{
		{ID: b.ID, Revision: b.Revision, Action: "disable", ReleaseID: vb},
		{ID: b.ID, Revision: b.Revision, Action: "draft", Label: "other"},
		{ID: p.ID, Revision: p.Revision, Action: "disable", ReleaseID: vb},
		{ID: p.ID, Revision: p.Revision, Action: "policy", Features: []api.ProductFeature{}},
	} {
		if _, err := h.products.Preview(reader, x); !errors.Is(err, access.ErrDenied) {
			t.Fatal("grant spill", err)
		}
	}
	p = h.submit(t, p, api.ProductChange{Action: "pause"})
	check(false, v19, false)
	p = h.submit(t, p, api.ProductChange{Action: "resume"})
	check(false, v19, true)
	p = h.submit(t, p, api.ProductChange{Action: "deprecate", ReleaseID: v19})
	checkSummary("2.0", 1)
	check(false, v19, false)
	p = h.submit(t, p, api.ProductChange{Action: "upgrade", ReleaseID: v2, InstallationID: i.ID})
	check(false, v2, true)
	v := h.currentDevice(t)
	applyDevice(t, h.device, h.manager, deviceChange(h.node, v.Revision, "offline"))
	check(false, v2, false)
	p = h.submit(t, p, api.ProductChange{Action: "uninstall", InstallationID: i.ID})
	if h.details(t, p).Installations[0].State != "disabled" {
		t.Fatal("installation remains active")
	}
	checkSummary("2.0", 0)
}

func TestProductScheduleRestartAndRevoke(t *testing.T) {
	h := softwareFixture(t)
	p, v := h.draft(t, h.product(t, "定时"), "2.0")
	p = h.submit(t, p, api.ProductChange{Action: "schedule", ReleaseID: v, ScheduledAt: h.now.Add(time.Minute).UnixMilli()})
	h.reopen()
	h.s = newAccounts(t, h.lab)
	h.attach()
	w := work.NewWorker(h.bus)
	h.products.Register(w)
	w.OnError = func(err error) { t.Fatal(err) }
	w.Cycle(t.Context())
	if h.details(t, p).Releases[0].State != "scheduled" {
		t.Fatal("early release")
	}
	h.now = h.now.Add(2 * time.Minute)
	w.Cycle(t.Context())
	w.Cycle(t.Context())
	detail := h.details(t, p)
	if detail.Product.Revision != p.Revision+1 || detail.Releases[0].State != "published" || detail.Releases[0].PublishedAt != h.now.UnixMilli() {
		t.Fatal("late release", detail)
	}
	var n int
	if err := h.db.Read().QueryRowContext(t.Context(), "SELECT count(*) FROM audit_records WHERE action='products.publish' AND target=?", v).Scan(&n); err != nil || n != 1 {
		t.Fatal("publication count", n, err)
	}
	p, next := h.draft(t, detail.Product, "maintenance")
	plan := api.ProductChange{Action: "schedule", ReleaseID: next, ScheduledAt: h.now.Add(time.Minute).UnixMilli()}
	p = h.submit(t, p, plan)
	p = h.submit(t, p, api.ProductChange{Action: "cancel", ReleaseID: next})
	if err := h.db.Read().QueryRowContext(t.Context(), "SELECT count(*) FROM jobs WHERE state='queued' AND target=?", next).Scan(&n); err != nil || n != 0 {
		t.Fatal("canceled job still holds capacity")
	}
	p = h.submit(t, p, plan)
	if err := h.s.Withdraw(h.admin, withdraw(h.binding)); err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(time.Minute)
	w.Cycle(t.Context())
	var state string
	if err := h.db.Read().QueryRowContext(t.Context(), "SELECT state FROM product_releases WHERE id=?", next).Scan(&state); err != nil || state != "draft" {
		t.Fatal("authority lost", state, err)
	}
}

func TestProductCancellationBeforeDisable(t *testing.T) {
	h := softwareFixture(t)
	p, v := h.draft(t, h.product(t, "禁用期间"), "2.0")
	p = h.submit(t, p, api.ProductChange{Action: "schedule", ReleaseID: v, ScheduledAt: h.now.Add(time.Minute).UnixMilli()})
	w := work.NewWorker(h.bus)
	h.products.Register(w)
	w.OnError = func(err error) { t.Fatal(err) }
	if impact, err := h.Preview(h.admin, "products", false); err != nil || impact.Token != "" || impact.Waiting != 1 {
		t.Fatal("scheduled job did not block disable", impact, err)
	}
	p = h.submit(t, p, api.ProductChange{Action: "cancel", ReleaseID: v})
	h.activate(t, "products", false)
	h.now = h.now.Add(2 * time.Minute)
	w.Cycle(t.Context())
	if _, err := h.products.List(h.manager); !errors.Is(err, access.ErrDenied) {
		t.Fatal("read while disabled", err)
	}
	h.activate(t, "products", true)
	w.Cycle(t.Context())
	if got := h.details(t, p); got.Releases[0].State != "draft" || got.Releases[0].PublishedAt != 0 {
		t.Fatal("missed trigger published", got)
	}
}

func TestProductConcurrentRevisionAndAtomicAudit(t *testing.T) {
	h := softwareFixture(t)
	p, v := h.draft(t, h.product(t, "竞争"), "1.0")
	c := api.ProductChange{Action: "publish", ID: p.ID, Revision: p.Revision, ReleaseID: v}
	token := func() api.ApplyProduct {
		ticket, err := h.products.Review(h.manager, api.ProductReview{Change: c, Proof: operatorProof()})
		if err != nil {
			t.Fatal(err)
		}
		return api.ApplyProduct{Change: c, Token: ticket.Token}
	}
	cmd := token()
	exec := func(query string) {
		t.Helper()
		if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error { _, err := tx.ExecContext(ctx, query); return err }); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TRIGGER fail_product BEFORE INSERT ON audit_records WHEN NEW.action='products.publish' BEGIN SELECT RAISE(ABORT,'injected'); END;`)
	if _, err := h.products.Apply(h.manager, cmd); err == nil {
		t.Fatal("audit error ignored")
	}
	if got := h.details(t, p); got.Product.Revision != p.Revision || got.Releases[0].State != "draft" {
		t.Fatal("partial publication")
	}
	exec("DROP TRIGGER fail_product")
	ch := make(chan error, 2)
	var wg sync.WaitGroup
	for _, x := range []api.ApplyProduct{cmd, token()} {
		wg.Go(func() { _, err := h.products.Apply(h.manager, x); ch <- err })
	}
	wg.Wait()
	close(ch)
	var success int
	for err := range ch {
		if err == nil {
			success++
		} else if !errors.Is(err, access.ErrConflict) {
			t.Fatal(err)
		}
	}
	if success != 1 {
		t.Fatal(success)
	}
}
