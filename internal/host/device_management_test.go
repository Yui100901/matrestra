package host

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	index "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	"github.com/Yui100901/matrestra/internal/modules/identity"
	devices "github.com/Yui100901/matrestra/internal/modules/identity/app"
	"github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	inventory "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	coordinates "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type deviceLab struct {
	*roleLab
	device  *devices.Service
	manager context.Context
	node    api.Node
	space   string
}

func deviceFixture(t *testing.T) *deviceLab {
	t.Helper()
	return deviceOn(t, featureFixture(t, catalog.Bundle, nodes.Bundle, identity.Bundle))
}

func deviceOn(t *testing.T, h *roleLab) *deviceLab {
	t.Helper()
	_, manager, _ := h.operator(t, "registrar", "nodes.types", "nodes.define", "nodes.create", "nodes.read", "nodes.manage",
		"identity.read", "identity.enroll", "identity.rotate", "identity.approve", "identity.revoke", "identity.offline", "identity.ban")
	inv := nodeService(h)
	n := addNode(t, inv, manager, nodeType(t, inv, manager, "传感器"), "入口")
	return makeDeviceLab(t, h, manager, n)
}

func makeDeviceLab(t *testing.T, h *roleLab, manager context.Context, n api.Node) *deviceLab {
	t.Helper()
	d, err := devices.New(h.runtime(), devices.Providers{Inventory: inventory.Inventory, Resolve: inventory.Resolve, Link: index.Link, Unlink: index.Unlink}, h.keyFor(t, devices.KeyPurpose))
	if err != nil {
		t.Fatal(err)
	}
	a, err := h.s.Me(manager)
	if err != nil {
		t.Fatal(err)
	}
	return &deviceLab{h, d, manager, n, a.Space.ID}
}

func keyPair(t *testing.T) (ed25519.PrivateKey, string) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return key, base64.RawURLEncoding.EncodeToString(pub)
}

func deviceChange(n api.Node, revision int64, action string) api.DeviceChange {
	return api.DeviceChange{NodeID: n.ID, NodeRevision: n.Revision, Revision: revision, Action: action}
}
func invite(n api.Node, revision int64, pk string, manual bool) api.DeviceChange {
	c := deviceChange(n, revision, "enroll")
	c.Minutes, c.PublicKey, c.Manual = 5, pk, manual
	return c
}
func applyDevice(t *testing.T, d *devices.Service, actor context.Context, c api.DeviceChange) api.DeviceResult {
	t.Helper()
	if _, err := d.Preview(actor, c); err != nil {
		t.Fatal("device preview", c.Action, err)
	}
	review := api.DeviceReview{Change: c}
	switch c.Action {
	case "enroll", "approve", "rotate":
		review.Proof = operatorProof()
	}
	ticket, err := d.Review(actor, review)
	if err != nil {
		t.Fatal("device proof", c.Action, err)
	}
	result, err := d.Apply(actor, api.ApplyDevice{Change: c, Token: ticket.Token})
	if err != nil {
		t.Fatal("device apply", c.Action, err)
	}
	return result
}

func TestDeviceManagementBoundPreviewAndHistory(t *testing.T) {
	h := deviceFixture(t)
	d := h.device
	if _, err := d.List(h.admin); !errors.Is(err, access.ErrDenied) {
		t.Fatal("privilege inherited", err)
	}
	_, pub := keyPair(t)
	c := invite(h.node, 0, pub, false)
	if ticket, err := d.Review(h.manager, api.DeviceReview{Change: c}); err == nil || ticket.Token != "" {
		t.Fatal("invitation without identity")
	}
	for _, bad := range []api.DeviceChange{
		invite(h.node, 0, "not-a-public-key", false),
		{NodeID: h.node.ID, NodeRevision: 1, Action: "enroll", PublicKey: pub, Minutes: 61},
		{NodeID: h.node.ID, NodeRevision: 1, Action: "delete"},
	} {
		if _, err := d.Preview(h.manager, bad); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("malformed", err)
		}
	}
	ticket, err := d.Review(h.manager, api.DeviceReview{Change: c, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	changed := c
	changed.Minutes++
	if v, err := d.Apply(h.manager, api.ApplyDevice{Change: changed, Token: ticket.Token}); err == nil || v.Code != "" {
		t.Fatal("ticket substitution")
	}
	changed = c
	changed.Manual = true
	if v, err := d.Apply(h.manager, api.ApplyDevice{Change: changed, Token: ticket.Token}); err == nil || v.Code != "" {
		t.Fatal("ticket changed admission policy")
	}
	_, changed.PublicKey = keyPair(t)
	changed.Manual = false
	if v, err := d.Apply(h.manager, api.ApplyDevice{Change: changed, Token: ticket.Token}); err == nil || v.Code != "" {
		t.Fatal("ticket changed public key")
	}
	registration := applyDevice(t, d, h.manager, c)
	v := registration.Device
	if v.KeyVersion != 1 || v.Revision != 1 || v.State != "invited" || v.Online || v.ExpiresAt != h.now.Add(5*time.Minute).UnixMilli() || v.ID == "" || registration.Code == "" {
		t.Fatal("unexpected invitation")
	}
	if _, err := d.Preview(h.manager, c); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale review", err)
	}
	if _, err := d.Preview(h.manager, invite(h.node, 1, pub, false)); !errors.Is(err, access.ErrConflict) {
		t.Fatal("key reuse", err)
	}
	if _, err := d.Preview(h.manager, deviceChange(h.node, 1, "approve")); !errors.Is(err, access.ErrConflict) {
		t.Fatal("approved without proof", err)
	}
	if _, err := d.Preview(h.manager, deviceChange(h.node, 1, "offline")); !errors.Is(err, access.ErrConflict) {
		t.Fatal("connected before proof", err)
	}
	list, err := d.List(h.manager)
	if err != nil || len(list) != 1 || list[0] != v {
		t.Fatal("projection", err)
	}
	data, err := json.Marshal(list)
	if err != nil || strings.Contains(string(data), registration.Code) || strings.Contains(string(data), pub) {
		t.Fatal("raw admission credential escaped")
	}
	var leaked bool
	if err := h.db.Read().QueryRowContext(t.Context(), `SELECT EXISTS(SELECT 1 FROM audit_records WHERE instr(target,?)>0 OR instr(cause,?)>0)
 OR EXISTS(SELECT 1 FROM device_codes WHERE instr(digest,?)>0 OR id=?)`, registration.Code, registration.Code, registration.Code, registration.Code).Scan(&leaked); err != nil || leaked {
		t.Fatal("stored code", err)
	}
	retire := api.NodeChange{ID: h.node.ID, Action: "retire", Revision: 1}
	if p, err := nodeService(h.roleLab).Preview(h.manager, retire); err != nil || !p.Referenced {
		t.Fatal("dangling identity", err)
	}
	// Failure of a dependent write rolls back the key, audit, ticket and session.
	failed := *d
	injected := errors.New("dependent unavailable")
	failed.Invalidate = func(context.Context, *sql.Tx, contract.Invalidation) error { return injected }
	delivered := false
	failed.Disconnect = func(contract.Invalidation) { delivered = true }
	ban := deviceChange(h.node, 1, "ban")
	confirm, err := d.Review(h.manager, api.DeviceReview{Change: ban, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	command := api.ApplyDevice{Change: ban, Token: confirm.Token}
	if _, err := failed.Apply(h.manager, command); !errors.Is(err, injected) || delivered {
		t.Fatal("not atomic", err)
	}
	d.Disconnect = func(event contract.Invalidation) {
		rows, err := d.List(h.manager)
		if err != nil || rows[0].Generation <= event.Generation {
			t.Fatal("not committed", err)
		}
		delivered = true
	}
	banned, err := d.Apply(h.manager, command)
	if err != nil || !delivered || banned.Device.State != "banned" || banned.Code != "" {
		t.Fatal("ban", err)
	}
	_, fresh := keyPair(t)
	if _, err := d.Preview(h.manager, invite(h.node, 2, fresh, false)); !errors.Is(err, access.ErrConflict) {
		t.Fatal("banned reissue", err)
	}
	removed := applyDevice(t, d, h.manager, deviceChange(h.node, 2, "unban"))
	if removed.Device.State != "revoked" {
		t.Fatal("unban restored trust")
	}
	if p, err := nodeService(h.roleLab).Preview(h.manager, retire); err != nil || p.Referenced {
		t.Fatal("reference after revocation", err)
	}
	next := applyDevice(t, d, h.manager, invite(h.node, 3, fresh, true))
	if next.Device.ID != v.ID || next.Device.KeyVersion != 2 || next.Code == registration.Code {
		t.Fatal("re-enrollment")
	}
	if err := h.db.Write(t.Context(), devices.BeforeResume); err != nil {
		t.Fatal(err)
	}
	if current, err := d.List(h.manager); err != nil || current[0].State != "paused" || current[0].Online {
		t.Fatal("restored trust", err)
	}
}

func TestDeviceScopeRequiresItsOwnAuthority(t *testing.T) {
	h := deviceFixture(t)
	who, viewer := h.account(t, "limited")
	h.bind(t, who, h.create(t, "接入观察", "identity.read"), coordinates.Scope(h.node))
	inv := nodeService(h.roleLab)
	other := addNode(t, inv, h.manager, nodeType(t, inv, h.manager, "其他"), "入口")
	if list, err := h.device.List(viewer); err != nil || len(list) != 1 || list[0].Node.ID != h.node.ID {
		t.Fatal("scope filter", err)
	}
	if _, err := inv.Detail(viewer, api.NodeRef{ID: h.node.ID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("inherited source permissions")
	}
	_, pub := keyPair(t)
	if _, err := h.device.Preview(viewer, invite(other, 0, pub, false)); !errors.Is(err, access.ErrDenied) {
		t.Fatal("cross target", err)
	}
	if _, err := h.device.Preview(viewer, invite(h.node, 0, pub, false)); !errors.Is(err, access.ErrDenied) {
		t.Fatal("read elevated to enrollment", err)
	}
	caps, err := h.s.Capabilities(viewer)
	if err != nil || len(caps.Objects) != 1 || caps.Objects[0].Module != "identity" || caps.Objects[0].ID != h.node.ID {
		t.Fatal("source scopes", err)
	}
	h.activate(t, "identity", false)
	if _, err := h.device.List(viewer); !errors.Is(err, access.ErrDenied) {
		t.Fatal("disabled module", err)
	}
}
