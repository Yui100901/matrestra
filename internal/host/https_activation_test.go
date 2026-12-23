//go:build license || complete

package host

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

// The fixture clock is also read by independent net/http goroutines.
func (h *licenseLab) wireClock() func(time.Duration) {
	var now atomic.Int64
	now.Store(h.now.UnixMilli())
	h.bus.Now = func() time.Time { return time.UnixMilli(now.Load()) }
	return func(delta time.Duration) {
		h.now = h.now.Add(delta)
		now.Store(h.now.UnixMilli())
	}
}

type wireClient struct {
	*terminal.Client
	device simulatedDevice
	ref    device.SoftwareRef
	last   []byte
	reply  device.Response
}

func (h *licenseLab) inviteClient(t *testing.T, send terminal.Transport, name string) *wireClient {
	t.Helper()
	n := addNode(t, nodeService(h.roleLab), h.manager, api.NodeType{ID: h.node.TypeID, Version: h.node.Version}, name)
	c := makeDeviceLab(t, h.roleLab, h.manager, n).issue(t, false)
	p, i := h.install(t, h.productA, h.releaseA, c.invite.Device.ID)
	h.productA = p
	x := &wireClient{device: c, ref: device.SoftwareRef{InstallationID: i.ID, ReleaseID: i.ReleaseID}}
	var err error
	x.Client, err = terminal.New(terminal.Identity{KeyVersion: 1, Capability: n.Version}, c.key, func(ctx context.Context, b []byte) (device.Response, error) {
		x.last = bytes.Clone(b)
		r, err := send(ctx, b)
		x.reply = r
		return r, err
	}, h.bus.Now)
	if err != nil {
		t.Fatal(err)
	}
	return x
}
func (x *wireClient) enroll(ctx context.Context, ref device.SoftwareRef) error {
	_, err := x.Enroll(ctx, device.Enrollment{Space: x.device.h.space, TypeID: x.device.h.node.TypeID, Code: x.device.invite.Code, Software: &ref})
	return err
}
func (x *wireClient) login(t *testing.T) {
	t.Helper()
	if err := x.enroll(t.Context(), x.ref); err != nil {
		t.Fatal("software enrollment", err)
	}
	if err := x.Connect(t.Context()); err != nil {
		t.Fatal("software proof", err)
	}
}

func (x *wireClient) claim(key string) device.Activation {
	return device.Activation{SoftwareRef: x.ref, RequestID: rand.Text(), Key: key}
}

func expectRejection(t *testing.T, err error, code device.Code) {
	t.Helper()
	if !errors.Is(err, terminal.Rejection{Code: code}) {
		t.Fatal("expected", code, "got", err)
	}
}

func (h *licenseLab) inject(t *testing.T, query string) {
	t.Helper()
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, query)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestHTTPSSoftwareAdmissionAndActivation(t *testing.T) {
	h := licenseFixture(t, https.Bundle)
	advance := h.wireClock()
	send, _, _, _ := startChannel(t, h.roleLab)
	ctx := t.Context()
	a, b := h.inviteClient(t, send, "一号机"), h.inviteClient(t, send, "二号机")
	other := a.ref
	other.ReleaseID = "unpublished"
	expectRejection(t, a.enroll(ctx, other), device.BusinessDenied)
	expectRejection(t, b.enroll(ctx, a.ref), device.BusinessDenied)
	a.login(t)
	b.login(t)
	issue := h.issueChange(2)
	issue.Terms.BindingLimit = 1
	keys := h.writeLicense(t, issue).Keys
	first := a.claim(keys[0].Key)
	_, err := b.Activate(ctx, first)
	expectRejection(t, err, device.BusinessDenied)
	if h.license(t, keys[0].ID).ActivatedAt != 0 {
		t.Fatal("spoofed activation")
	}

	h.inject(t, `CREATE TRIGGER fail_binding BEFORE INSERT ON license_activations BEGIN SELECT RAISE(ABORT,'injected'); END;`)
	_, err = a.Activate(ctx, first)
	expectRejection(t, err, device.Unavailable)
	failed := a.last
	signed, err := device.Parse(failed)
	if err != nil {
		t.Fatal(err)
	}
	req, err := signed.Verify(a.device.key.Public().(ed25519.PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err = h.db.Read().QueryRow("SELECT count(*) FROM device_receipts WHERE message_id=?", req.ID).Scan(&n); err != nil || n != 0 {
		t.Fatal("storage failure consumed message", err)
	}
	d := h.commercialDetail(t, keys[0].ID)
	if len(d.Bindings) != 0 || d.License.ActivatedAt != 0 {
		t.Fatal("failed activation committed")
	}
	h.inject(t, "DROP TRIGGER fail_binding")
	grant, err := a.Activate(ctx, first)
	if err != nil || grant.ExpiresAt != h.now.Add(time.Hour).UnixMilli() || bytes.Equal(failed, a.last) {
		t.Fatal("fresh signed retry", err)
	}
	response, _ := json.Marshal(a.reply)
	if bytes.Contains(response, []byte(first.Key)) || bytes.Contains(response, []byte(a.device.invite.Code)) {
		t.Fatal("secret in response")
	}
	if r, err := send(ctx, a.last); err != nil || r.Code != device.Replayed {
		t.Fatal("activation replay", err)
	}
	if v, err := a.Activate(ctx, first); err != nil || v != grant {
		t.Fatal("activation receipt", err)
	}
	changed := first
	changed.Key = keys[1].Key
	_, err = a.Activate(ctx, changed)
	expectRejection(t, err, device.Conflict)
	_, err = b.Activate(ctx, b.claim(first.Key))
	expectRejection(t, err, device.BindingQuota)
	if r, err := send(ctx, b.last); err != nil || r.Code != device.Replayed {
		t.Fatal("repeated denial", err)
	}
	if state := b.device.h.currentDevice(t); state.LastDenial != string(device.BindingQuota) || state.DeniedAt != h.now.UnixMilli() || !state.Online {
		t.Fatal("missing safe reason or invalidated unrelated session")
	}
	advance(time.Minute)
	if err := a.Renew(ctx); err != nil {
		t.Fatal(err)
	}
	d = h.commercialDetail(t, keys[0].ID)
	if len(d.Bindings) != 1 || d.License.Revision != 2 || d.License.ExpiresAt != grant.ExpiresAt || d.Bindings[0].ID != grant.BindingID {
		t.Fatal("side effect repeated or session extended commercial term")
	}
	h.cleanSnapshot(t, append(keys, api.IssuedKey{Key: a.device.invite.Code}, api.IssuedKey{Key: b.device.invite.Code}))
}
