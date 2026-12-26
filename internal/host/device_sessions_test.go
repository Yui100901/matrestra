package host

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/protocol/device"
)

type simulatedDevice struct {
	h      *deviceLab
	key    ed25519.PrivateKey
	invite api.DeviceResult
}

func (h *deviceLab) issue(t *testing.T, manual bool) simulatedDevice {
	t.Helper()
	key, pub := keyPair(t)
	v := applyDevice(t, h.device, h.manager, invite(h.node, 0, pub, manual))
	return simulatedDevice{h, key, v}
}
func (c simulatedDevice) request(op string) device.Request {
	d := c.invite.Device
	return device.NewRequest(c.h.now, op, d.Node.Version, d.KeyVersion)
}
func (c simulatedDevice) enrollment(space, typ, code string) device.Request {
	req := c.request("enroll")
	req.Body, _ = json.Marshal(device.Enrollment{Space: space, TypeID: typ, Code: code})
	return req
}
func (c simulatedDevice) sign(t *testing.T, req device.Request) []byte {
	t.Helper()
	kid := "device." + c.invite.Device.ID
	if req.Operation == "enroll" {
		kid, _ = device.KeyID(c.invite.Code)
	}
	packet, err := device.Sign(c.key, kid, req)
	if err != nil {
		t.Fatal(err)
	}
	return packet
}
func (c simulatedDevice) send(t *testing.T, req device.Request, want device.Code) device.Response {
	t.Helper()
	reply, err := c.h.device.Exchange(t.Context(), c.sign(t, req), nil)
	if err != nil || reply.Code != want {
		t.Fatalf("%s: code=%s, want %s (storage error %v)", req.Operation, reply.Code, want, err)
	}
	if want == device.OK && (reply.Correlation != req.ID || reply.DeviceID != c.invite.Device.ID) {
		t.Fatal("mismatched response")
	}
	if want != device.OK && (reply.DeviceID != "" || reply.Session != "" || len(reply.Body) != 0) {
		t.Fatal("denial included private fields")
	}
	return reply
}
func (c simulatedDevice) enroll(t *testing.T) device.Response {
	t.Helper()
	return c.send(t, c.enrollment(c.h.space, c.h.node.TypeID, c.invite.Code), device.OK)
}
func (c simulatedDevice) challenge(t *testing.T) device.Request {
	t.Helper()
	r := c.send(t, c.request("probe"), device.OK)
	var v device.Challenge
	if device.Decode(r.Body, &v) != nil || v.Nonce == "" || v.ExpiresAt <= c.h.now.UnixMilli() {
		t.Fatal("missing challenge")
	}
	q := c.request("connect")
	q.Generation = r.Generation
	q.Body, _ = json.Marshal(device.Connect{Nonce: v.Nonce})
	return q
}
func (c simulatedDevice) connect(t *testing.T) device.Response {
	t.Helper()
	return c.send(t, c.challenge(t), device.OK)
}
func (c simulatedDevice) use(session device.Response, op string) device.Request {
	req := c.request(op)
	req.Session, req.Generation = session.Session, session.Generation
	return req
}
func (h *deviceLab) currentDevice(t *testing.T) api.Device {
	t.Helper()
	list, err := h.device.List(h.manager)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range list {
		if v.Node.ID == h.node.ID {
			return v
		}
	}
	t.Fatal("device missing")
	return api.Device{}
}

func TestDeviceRegistrationScopedPossessionAndRace(t *testing.T) {
	h := deviceFixture(t)
	c := h.issue(t, false)
	req := c.enrollment(h.space, h.node.TypeID, c.invite.Code)
	c.send(t, c.enrollment("other", h.node.TypeID, c.invite.Code), device.Denied)
	c.send(t, c.enrollment(h.space, "other", c.invite.Code), device.Denied)
	c.send(t, c.enrollment(h.space, h.node.TypeID, c.invite.Code+"x"), device.Denied)
	forged := c
	forged.key, _ = keyPair(t)
	forged.send(t, req, device.Denied)
	specified := req
	specified.ID = rand.Text()
	specified.Body = []byte(`{"nodeId":"different"}`)
	c.send(t, specified, device.Invalid)
	expired := req
	expired.ExpiresAt = h.now.UnixMilli()
	c.send(t, expired, device.Expired)
	// Submit distinct messages bearing the same valid one-time code.
	var wg sync.WaitGroup
	replies := make(chan device.Code, 8)
	for range cap(replies) {
		msg := req
		msg.ID = rand.Text()
		packet := c.sign(t, msg)
		wg.Go(func() {
			r, err := h.device.Exchange(t.Context(), packet, nil)
			if err != nil {
				t.Error(err)
			}
			replies <- r.Code
		})
	}
	wg.Wait()
	close(replies)
	won := 0
	for code := range replies {
		if code == device.OK {
			won++
		} else if code != device.Denied {
			t.Fatal(code)
		}
	}
	if won != 1 || h.currentDevice(t).State != "active" {
		t.Fatal("winner count", won)
	}
	c.send(t, req, device.Denied)
	noGrant := c.connect(t)
	c.send(t, c.use(noGrant, "action"), device.Unsupported)
	h.activate(t, "identity", false)
	c.send(t, c.use(noGrant, "renew"), device.Unavailable)
}

func TestDeviceRegistrationExpiryAndManualAdmission(t *testing.T) {
	h := deviceFixture(t)
	c := h.issue(t, false)
	h.now = h.now.Add(5 * time.Minute)
	c.send(t, c.enrollment(h.space, h.node.TypeID, c.invite.Code), device.Denied)
	key, pub := keyPair(t)
	next := applyDevice(t, h.device, h.manager, invite(h.node, 1, pub, true))
	current := simulatedDevice{h, key, next}
	if current.enroll(t).State != "pending" {
		t.Fatal("bypassed admission")
	}
	current.send(t, current.request("probe"), device.Denied)
	command := deviceChange(h.node, h.currentDevice(t).Revision, "approve")
	if _, err := h.device.Review(h.manager, api.DeviceReview{Change: command}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("issuer approved")
	}
	_, reviewer, _ := h.operator(t, "peer", "identity.read", "identity.approve")
	if ticket, err := h.device.Review(reviewer, api.DeviceReview{Change: command}); err == nil || ticket.Token != "" {
		t.Fatal("admission without identity")
	}
	applyDevice(t, h.device, reviewer, command)
	current.connect(t)
}

func TestDeviceImpactBoundToLiveSessionAndAuthority(t *testing.T) {
	h := deviceFixture(t)
	c := h.issue(t, false)
	c.enroll(t)
	live := c.connect(t)
	d := h.device
	revision := h.currentDevice(t).Revision
	offline := deviceChange(h.node, revision, "offline")
	revoke := deviceChange(h.node, revision, "revoke")
	_, pub := keyPair(t)
	rotate := invite(h.node, revision, pub, false)
	rotate.Action = "rotate"
	if ticket, err := d.Review(h.manager, api.DeviceReview{Change: rotate}); err == nil || ticket.Token != "" {
		t.Fatal("key replacement without identity")
	}
	ticket, err := d.Review(h.manager, api.DeviceReview{Change: offline})
	if err != nil || ticket.Token == "" {
		t.Fatal("interruption must only need acknowledgment", err)
	}
	cmd := api.ApplyDevice{Change: offline, Token: ticket.Token}
	for _, bad := range []api.ApplyDevice{
		{Change: offline}, {Change: revoke, Token: ticket.Token}, {Change: rotate, Token: ticket.Token},
	} {
		if v, err := d.Apply(h.manager, bad); err == nil || v.Code != "" {
			t.Fatal("missing or substituted impact ticket", bad.Change.Action)
		}
	}
	// A new connection during the review must require a fresh decision.
	newSession := c.connect(t)
	if _, err := d.Apply(h.manager, cmd); !errors.Is(err, access.ErrConflict) || newSession.Generation == live.Generation {
		t.Fatal("disconnected a different session", err)
	}
	revoke.Revision = h.currentDevice(t).Revision
	_, operator, grant := h.operator(t, "disconnect", "identity.read", "identity.revoke")
	limited, err := d.Review(operator, api.DeviceReview{Change: revoke})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Apply(operator, api.ApplyDevice{Change: revoke, Token: limited.Token}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked authority", err)
	}
	ticket, err = d.Review(h.manager, api.DeviceReview{Change: revoke})
	if err != nil {
		t.Fatal(err)
	}
	// Only heartbeat data changed. The same session must still be revocable.
	h.now = h.now.Add(time.Second)
	c.send(t, c.use(newSession, "renew"), device.OK)
	cmd = api.ApplyDevice{Change: revoke, Token: ticket.Token}
	got, err := d.Apply(h.manager, cmd)
	if err != nil || got.Device.Online || got.Device.State != "revoked" || got.Code != "" {
		t.Fatal("revoke after heartbeat", err)
	}
	c.send(t, c.use(newSession, "renew"), device.Denied)
	if _, err := d.Apply(h.manager, cmd); !errors.Is(err, access.ErrConflict) {
		t.Fatal("replayed withdrawal", err)
	}
}

func TestDeviceSessionsRotateKickBanAndExpiry(t *testing.T) {
	h := deviceFixture(t)
	c := h.issue(t, false)
	c.enroll(t)
	first := c.connect(t)
	if first.Session == "" || first.IdleUntil != h.now.Add(device.SessionIdle).UnixMilli() {
		t.Fatal("bad idle deadline")
	}
	h.now = h.now.Add(time.Minute)
	renewed := c.send(t, c.use(first, "renew"), device.OK)
	if renewed.IdleUntil <= first.IdleUntil || renewed.Generation != first.Generation {
		t.Fatal("renewal")
	}
	c.send(t, c.use(renewed, "disconnect"), device.OK)
	c.send(t, c.use(renewed, "renew"), device.Denied)
	reconnected := c.connect(t)
	if reconnected.Generation <= first.Generation || reconnected.Session == first.Session {
		t.Fatal("reconnected stale session")
	}
	delayed := c.challenge(t)
	applyDevice(t, h.device, h.manager, deviceChange(h.node, h.currentDevice(t).Revision, "offline"))
	c.send(t, delayed, device.Denied)
	c.send(t, c.use(reconnected, "renew"), device.Denied)
	live := c.connect(t)
	h.now = h.now.Add(device.SessionIdle)
	c.send(t, c.use(live, "renew"), device.Denied)
	if h.currentDevice(t).Online {
		t.Fatal("expired session still online")
	}
	live = c.connect(t)
	key, pub := keyPair(t)
	rotate := invite(h.node, h.currentDevice(t).Revision, pub, false)
	rotate.Action = "rotate"
	fresh := simulatedDevice{h, key, applyDevice(t, h.device, h.manager, rotate)}
	c.send(t, c.use(live, "renew"), device.Denied)
	c.send(t, c.request("probe"), device.Denied)
	fresh.enroll(t)
	active := fresh.connect(t)
	applyDevice(t, h.device, h.manager, deviceChange(h.node, h.currentDevice(t).Revision, "ban"))
	fresh.send(t, fresh.use(active, "renew"), device.Denied)
	fresh.send(t, fresh.request("probe"), device.Denied)
	applyDevice(t, h.device, h.manager, deviceChange(h.node, h.currentDevice(t).Revision, "unban"))
	fresh.send(t, fresh.request("probe"), device.Denied)
	if h.currentDevice(t).Online {
		t.Fatal("late traffic revived a banned session")
	}
}

func TestDeviceReceiptIsAtomicWithEffect(t *testing.T) {
	h := deviceFixture(t)
	c := h.issue(t, false)
	c.enroll(t)
	live := c.connect(t)
	denied := c.use(live, "example")
	calls := 0
	packet := c.sign(t, denied)
	before := h.currentDevice(t)
	effect := func(ctx context.Context, tx *sql.Tx, who contract.Subject, q device.Request) (json.RawMessage, device.Code, error) {
		if who.Space != h.space || who.DeviceID != live.DeviceID || who.NodeID != h.node.ID || who.SessionID != live.Session {
			t.Fatal("wrong actor")
		}
		calls++
		_, err := tx.ExecContext(ctx, "UPDATE device_identities SET state='revoked' WHERE id=?", who.DeviceID)
		return nil, device.Denied, err
	}
	h.now = h.now.Add(time.Second)
	if reply, err := h.device.Exchange(t.Context(), packet, effect); err != nil || reply.Code != device.Denied {
		t.Fatal(err, reply.Code)
	}
	// Only the authenticated denial projection can change. All business
	// effects, including the attempted revocation, must have rolled back.
	before.LastDenial, before.DeniedAt = string(device.Denied), h.now.UnixMilli()
	if h.currentDevice(t) != before {
		t.Fatal("partial effect or missing denial projection")
	}
	if reply, err := h.device.Exchange(t.Context(), packet, effect); err != nil || reply.Code != device.Replayed || calls != 1 {
		t.Fatal("denied replay", err)
	}
	failed := c.use(live, "example")
	fault := errors.New("storage failure")
	if r, err := h.device.Exchange(t.Context(), c.sign(t, failed), func(context.Context, *sql.Tx, contract.Subject, device.Request) (json.RawMessage, device.Code, error) {
		return nil, device.OK, fault
	}); !errors.Is(err, fault) || r.Code != device.Unavailable || r.Session != "" {
		t.Fatal("failure returned success", err)
	}
	if h.currentDevice(t) != before {
		t.Fatal("failure refreshed session")
	}
	c.send(t, failed, device.Unsupported)
	c.send(t, failed, device.Replayed)
}

// Shares the label, both host addresses, the type and a synthetic topic.
// None of these routing facts can replace a verified key or session.
func TestDeviceIdenticalRoutesAreNotIdentity(t *testing.T) {
	h := deviceFixture(t)
	ctx := t.Context()
	a := h.issue(t, false)
	a.enroll(t)
	one := a.connect(t)
	inv := nodeService(h.roleLab)
	ty, err := inv.Version(h.manager, api.TypeRef{ID: h.node.TypeID, Version: h.node.Version})
	if err != nil {
		t.Fatal(err)
	}
	other := addNode(t, inv, h.manager, ty, h.node.Name)
	peer := makeDeviceLab(t, h.roleLab, h.manager, other)
	b := peer.issue(t, false)
	b.enroll(t)
	two := b.connect(t)
	if one.DeviceID == two.DeviceID || one.Session == two.Session {
		t.Fatal("identity collision")
	}
	// The signed key ID is only a hint. Even a known valid session for the
	// target device requires the corresponding private key.
	swapped := a
	swapped.invite = b.invite
	swapped.send(t, swapped.use(two, "renew"), device.Denied)
	a.send(t, a.use(two, "renew"), device.Denied)
	for _, client := range []struct {
		d       simulatedDevice
		session device.Response
		node    string
	}{{a, one, h.node.ID}, {b, two, other.ID}} {
		q := client.d.use(client.session, "sample")
		q.Body, _ = json.Marshal(map[string]string{"topic": "shared/room", "node": other.ID})
		var actual string
		response, err := h.device.Exchange(ctx, client.d.sign(t, q), func(_ context.Context, _ *sql.Tx, who contract.Subject, _ device.Request) (json.RawMessage, device.Code, error) {
			actual = who.NodeID
			return nil, device.Unsupported, nil
		})
		if err != nil || actual != client.node || response.Code != device.Unsupported {
			t.Fatal("untrusted routing metadata", err)
		}
	}
}
