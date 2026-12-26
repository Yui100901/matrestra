package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	identity "github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/modules/licenses/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/protocol/device"
)

type installedClient struct {
	client       simulatedDevice
	session      device.Response
	installation api.Installation
	subject      identity.Subject
}

func (h *licenseLab) terminal(t *testing.T, name string) installedClient {
	t.Helper()
	n := addNode(t, nodeService(h.roleLab), h.manager, api.NodeType{ID: h.node.TypeID, Version: h.node.Version}, name)
	lab := makeDeviceLab(t, h.roleLab, h.manager, n)
	c := lab.issue(t, false)
	p, i := h.install(t, h.productA, h.releaseA, c.invite.Device.ID)
	h.productA = p
	c.enroll(t)
	session := c.connect(t)
	return installedClient{c, session, i, h.record(t, i.DeviceID)}
}
func (c installedClient) claim(key string) contract.Activation {
	return contract.Activation{InstallationID: c.installation.ID, ReleaseID: c.installation.ReleaseID, Key: key, RequestID: rand.Text()}
}
func (h *licenseLab) activateKey(ctx context.Context, d identity.Subject, c contract.Activation) (contract.Activated, error) {
	var out contract.Activated
	err := h.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		out, err = h.licensing.Activate(ctx, tx, d, c)
		return err
	})
	return out, err
}
func (h *licenseLab) commercialDetail(t *testing.T, id string) api.LicenseDetail {
	t.Helper()
	v, err := h.licensing.Detail(h.seller, api.LicenseRef{ID: id, ProductID: h.productA.ID})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestBindingFinalSlotAndSinglePrimary(t *testing.T) {
	h := licenseFixture(t)
	a, b, c := h.terminal(t, "甲"), h.terminal(t, "乙"), h.terminal(t, "丙")
	issue := h.issueChange(3)
	issue.Terms.BindingLimit = 1
	keys := h.writeLicense(t, issue).Keys
	race := func(x, y installedClient, k1, k2 string, rejection error) {
		t.Helper()
		results := make(chan error, 2)
		var wg sync.WaitGroup
		for i, client := range []installedClient{x, y} {
			wg.Go(func() {
				_, err := h.activateKey(t.Context(), client.subject, client.claim([]string{k1, k2}[i]))
				results <- err
			})
		}
		wg.Wait()
		close(results)
		accepted := 0
		for err := range results {
			if err == nil {
				accepted++
			} else if !errors.Is(err, rejection) {
				t.Fatal("unexpected loser", err)
			}
		}
		if accepted != 1 {
			t.Fatal("accepted", accepted)
		}
	}
	race(a, b, keys[0].Key, keys[0].Key, contract.ErrQuota)
	race(c, c, keys[1].Key, keys[2].Key, access.ErrConflict)
	var bound, started, receipts int
	if err := h.db.Read().QueryRowContext(t.Context(), `SELECT (SELECT count(*) FROM license_bindings WHERE ended_at=0),
 (SELECT count(*) FROM license_registry WHERE activated_at>0),(SELECT count(*) FROM license_activations)`).Scan(&bound, &started, &receipts); err != nil || bound != 2 || started != 2 || receipts != 2 {
		t.Fatal("partial losing effect", err)
	}
	h.cleanSnapshot(t, keys)
}

func TestBindingTransferRecallAndLowerLimits(t *testing.T) {
	h := licenseFixture(t)
	a, b, c := h.terminal(t, "甲"), h.terminal(t, "乙"), h.terminal(t, "丙")
	issue := h.issueChange(1)
	issue.Terms.BindingLimit = 0
	issue.Terms.SeatLimit = 1
	key := h.writeLicense(t, issue).Keys[0]
	ctx := t.Context()
	req := a.claim(key.Key)
	first, err := h.activateKey(ctx, a.subject, req)
	if err != nil || first.ExpiresAt != h.now.Add(time.Hour).UnixMilli() {
		t.Fatal("activation", err)
	}
	h.now = h.now.Add(time.Minute)
	for _, retry := range []contract.Activation{req, a.claim(key.Key)} {
		if v, err := h.activateKey(ctx, a.subject, retry); err != nil || v != first {
			t.Fatal("activation reset", err)
		}
	}
	if _, err := h.activateKey(ctx, b.subject, req); !errors.Is(err, access.ErrDenied) {
		t.Fatal("used another device installation", err)
	}
	different := req
	different.Key = "mlic1_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	if _, err := h.activateKey(ctx, a.subject, different); !errors.Is(err, access.ErrConflict) {
		t.Fatal("reused idempotency key", err)
	}
	changed := req
	changed.ReleaseID = "not-installed"
	if _, err := h.activateKey(ctx, a.subject, changed); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unverified release", err)
	}
	if _, err := h.activateKey(ctx, b.subject, b.claim(key.Key)); err != nil {
		t.Fatal("binding limit coupled to seats", err)
	}
	d := h.commercialDetail(t, key.ID)
	if len(d.Bindings) != 2 || !d.Bindings[0].Online || d.License.Revision != 3 || d.License.ExpiresAt != first.ExpiresAt {
		t.Fatal("binding count or term")
	}
	oldSeat := bidder{a, contract.Claim{InstallationID: a.installation.ID, ReleaseID: a.installation.ReleaseID, BindingID: first.BindingID, BindingGeneration: first.Generation}}
	h.occupy(t, oldSeat)
	h.seats(t, key.ID, 1)
	lower := changeLicense(d.License, "limits", 0)
	lower.Limits = &api.LicenseLimits{BindingLimit: 1, SeatLimit: 0}
	impact, err := h.licensing.Preview(h.seller, lower)
	if err != nil || len(impact.OverLimit) != 1 || impact.OverLimit[0] != b.installation.ID {
		t.Fatal("missing excess list", err)
	}
	if _, err := h.licensing.Review(h.seller, api.LicenseReview{Change: lower}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("silent reduction", err)
	}
	if _, err := h.licensing.Apply(h.seller, api.ApplyLicense{Change: lower}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("bypassed excess binding check", err)
	}
	move := changeLicense(d.License, "transfer", 0)
	move.BindingID, move.Destination = first.BindingID, c.installation.ID
	impact, err = h.licensing.Preview(h.seller, move)
	if err != nil || impact.ProductRevision != h.productA.Revision || impact.DestinationRevision != c.installation.Revision || impact.DeviceRevision < 1 ||
		!slices.Equal(impact.Affected, []string{a.installation.ID}) || !slices.Equal(impact.Occupied, impact.Affected) || !slices.Equal(impact.Displaced, impact.Occupied) {
		t.Fatal("transfer did not show the exact source and destination effects", err)
	}
	occupied := move
	occupied.Destination = b.installation.ID
	if _, err := h.licensing.Review(h.seller, api.LicenseReview{Change: occupied}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("already bound destination", err)
	}
	cmd := h.command(t, h.seller, move)
	fail := errors.New("injected lease callback failure")
	h.licensing.Recall = func(_ context.Context, _ *sql.Tx, r contract.Recall) error {
		if r.BindingID != first.BindingID || r.LicenseID != key.ID || r.Reason != "transfer" {
			t.Fatal("incorrect recall")
		}
		return fail
	}
	if _, err := h.licensing.Apply(h.seller, cmd); !errors.Is(err, fail) {
		t.Fatal("ignored lease error", err)
	}
	if got := h.commercialDetail(t, key.ID); got.License.Revision != 3 || got.Bindings[0].ID != first.BindingID {
		t.Fatal("partial transfer")
	}
	h.seats(t, key.ID, 1)
	h.licensing.Recall = nil
	if _, err := h.licensing.Apply(h.seller, cmd); err != nil {
		t.Fatal("transfer retry", err)
	}
	h.seats(t, key.ID, 0)
	if _, err = h.heartbeat(ctx, oldSeat, false); !errors.Is(err, access.ErrDenied) {
		t.Fatal("old seat after transfer", err)
	}
	for _, retry := range []contract.Activation{req, a.claim(key.Key)} {
		if _, err := h.activateKey(ctx, a.subject, retry); !errors.Is(err, access.ErrDenied) {
			t.Fatal("moved device rebound", err)
		}
	}
	if v, err := h.activateKey(ctx, c.subject, c.claim(key.Key)); err != nil || v.BindingID == first.BindingID || v.ExpiresAt != first.ExpiresAt {
		t.Fatal("moved binding", err)
	}
	d = h.commercialDetail(t, key.ID)
	unbind := changeLicense(d.License, "unbind", 0)
	for _, row := range d.Bindings {
		if row.InstallationID == b.installation.ID {
			unbind.BindingID = row.ID
		}
	}
	h.writeLicense(t, unbind)
	if _, err := h.activateKey(ctx, b.subject, b.claim(key.Key)); !errors.Is(err, access.ErrDenied) {
		t.Fatal("old machine undid unbind", err)
	}
	lower.Revision = h.license(t, key.ID).Revision
	h.writeLicense(t, lower)
	d = h.commercialDetail(t, key.ID)
	if len(d.Bindings) != 1 || d.Bindings[0].InstallationID != c.installation.ID || d.License.Terms.BindingLimit != 1 || d.License.Terms.SeatLimit != 0 {
		t.Fatal("limit change")
	}
	h.alter(t, d.License, "ban", 0)
	if d = h.commercialDetail(t, key.ID); len(d.Bindings) != 0 {
		t.Fatal("banned license still bound")
	}
	if _, err := h.activateKey(ctx, c.subject, c.claim(key.Key)); !errors.Is(err, access.ErrDenied) {
		t.Fatal("banned license activated")
	}
}

func TestBindingExpiryRenewalAndSupersededLicense(t *testing.T) {
	h := licenseFixture(t)
	a := h.terminal(t, "甲")
	issue := h.issueChange(2)
	issue.Terms.DurationSeconds = 60
	keys := h.writeLicense(t, issue).Keys
	req := a.claim(keys[0].Key)
	r, err := h.activateKey(t.Context(), a.subject, req)
	if err != nil {
		t.Fatal(err)
	}
	v := h.license(t, keys[0].ID)
	cmd := h.command(t, h.seller, changeLicense(v, "renew", 30))
	h.now = time.UnixMilli(r.ExpiresAt)
	if _, err := h.activateKey(t.Context(), a.subject, req); !errors.Is(err, access.ErrDenied) {
		t.Fatal("replay at expiry", err)
	}
	if _, err := h.licensing.Apply(h.seller, cmd); err == nil {
		t.Fatal("crossed state without review")
	}
	v = h.alter(t, h.license(t, v.ID), "renew", 30)
	if v.ExpiresAt != r.ExpiresAt+30000 || v.ActivatedAt != r.ExpiresAt-60000 {
		t.Fatal("renewal changed start")
	}
	h.now = h.now.Add(30 * time.Second)
	second, err := h.activateKey(t.Context(), a.subject, a.claim(keys[1].Key))
	if err != nil || second.Generation <= r.Generation || second.BindingID == r.BindingID {
		t.Fatal("expired primary replacement", err)
	}
	h.alter(t, h.license(t, v.ID), "renew", 60)
	if _, err := h.activateKey(t.Context(), a.subject, req); !errors.Is(err, access.ErrDenied) {
		t.Fatal("restored stale binding", err)
	}
	if got := h.commercialDetail(t, keys[0].ID); len(got.Bindings) != 0 {
		t.Fatal("two primaries")
	}
	v = h.alter(t, h.license(t, keys[1].ID), "revoke", 0)
	h.now = h.now.Add(time.Second)
	v = h.alter(t, v, "restore", 0)
	if v.ExpiresAt != second.ExpiresAt || len(h.commercialDetail(t, v.ID).Bindings) != 0 {
		t.Fatal("restored binding or time")
	}
}
