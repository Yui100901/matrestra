//go:build resources || complete

package host

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/internal/modules/identity"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/nodeagent"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

func serverLab(t *testing.T) *deviceLab {
	t.Helper()
	h := featureFixture(t, catalog.Bundle, nodes.Bundle, identity.Bundle, https.Bundle)
	_, manager, _ := h.operator(t, "registrar", "nodes.types", "nodes.create", "nodes.read", "identity.read", "identity.enroll", "identity.rotate", "identity.revoke", "identity.offline", "identity.ban")
	n, err := nodeService(h).Save(manager, api.SaveNode{Change: api.NodeChange{Action: "create", Name: "仅出站", TypeID: "builtin.server", Version: 1, Endpoints: []api.NodeEndpoint{}}})
	if err != nil {
		t.Fatal(err)
	}
	return makeDeviceLab(t, h, manager, n)
}

type connected chan struct{}

func (c connected) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte("节点已连接")) {
		select {
		case c <- struct{}{}:
		default:
		}
	}
	return len(p), nil
}

func TestHTTPSNodeCommand(t *testing.T) {
	h := serverLab(t)
	h.bus.Now = time.Now
	cfg, pool := tlsFixture(t)
	_, origin, _, _ := startConfiguredChannel(t, h.roleLab, cfg, pool)
	dir := filepath.Join(t.TempDir(), "agent")
	ctx := t.Context()
	var b bytes.Buffer
	if err := nodeagent.Command(ctx, []string{"init", "--state", dir, "--origin", origin, "--ca", cfg.DeviceCert}, nil, &b); err != nil {
		t.Fatal(err)
	}
	pub := strings.Fields(b.String())[1]
	invitation := applyDevice(t, h.device, h.manager, invite(h.node, 0, pub, true))
	if !strings.Contains(b.String(), invitation.Device.KeyHint) {
		t.Fatal("fingerprint mismatch")
	}
	b.Reset()
	enroll := func(space string) error {
		return nodeagent.Command(ctx, []string{"enroll", "--state", dir, "--space", space, "--type", h.node.TypeID, "--capability", "1", "--key-version", "1"}, strings.NewReader(invitation.Code), &b)
	}
	if enroll("wrong") == nil || enroll(h.space) != nil || h.currentDevice(t).State != "pending" || enroll(h.space) == nil {
		t.Fatal("manual admission")
	}
	state, err := os.ReadFile(filepath.Join(dir, "identity.json"))
	if err != nil || bytes.Contains(state, []byte(invitation.Code)) || strings.Contains(b.String(), invitation.Code) {
		t.Fatal("registration state")
	}
	run := []string{"run", "--state", dir}
	if nodeagent.Command(ctx, run, nil, &b) == nil {
		t.Fatal("pending connected")
	}
	_, reviewer, _ := h.operator(t, "reviewer", "identity.read", "identity.approve")
	applyDevice(t, h.device, reviewer, deviceChange(h.node, h.currentDevice(t).Revision, "approve"))
	var previous int64
	for range 2 {
		active, cancel := context.WithTimeout(ctx, 5*time.Second)
		done := make(chan error, 1)
		ready := make(connected, 1)
		go func() { done <- nodeagent.Command(active, run, nil, ready) }()
		select {
		case <-ready:
		case err := <-done:
			cancel()
			t.Fatal("not connected", err)
		case <-active.Done():
			cancel()
			t.Fatal("connection timeout")
		}
		current := h.currentDevice(t)
		if !current.Online || !current.NodeAgent || current.AgentLastSeen == 0 || current.ID != invitation.Device.ID || current.Generation <= previous || current.Channel != "https" {
			cancel()
			t.Fatal("identity or generation")
		}
		if nodeagent.Command(active, run, nil, io.Discard) == nil {
			cancel()
			t.Fatal("parallel process")
		}
		cancel()
		if err := <-done; err != nil || h.currentDevice(t).Online {
			t.Fatal("orderly stop", err)
		}
		if stopped := h.currentDevice(t); stopped.NodeAgent || stopped.AgentLastSeen != current.AgentLastSeen {
			t.Fatal("lost last communication or stale connection")
		}
		previous = current.Generation
	}
	raw, err := os.ReadFile(filepath.Join(dir, "identity.json"))
	if err != nil || !bytes.Equal(raw, state) {
		t.Fatal("session persisted")
	}
	applyDevice(t, h.device, h.manager, deviceChange(h.node, h.currentDevice(t).Revision, "revoke"))
	if nodeagent.Command(ctx, run, nil, &b) == nil {
		t.Fatal("revoked identity connected")
	}
}

func TestHTTPSNodeExclusiveRenewal(t *testing.T) {
	h := serverLab(t)
	advance := h.wireClock()
	send, _, _, _ := startChannel(t, h.roleLab)
	ctx := t.Context()
	x := h.issue(t, false)
	newClient := func() *terminal.Client {
		c, err := terminal.New(terminal.Identity{Capability: 1, KeyVersion: 1}, x.key, send, h.bus.Now)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := newClient()
	in := device.Enrollment{TypeID: h.node.TypeID, Space: h.space, Code: x.invite.Code, Server: true}
	if _, err := c.Enroll(ctx, in); err != nil {
		t.Fatal(err)
	}
	if _, err := newClient().Enroll(ctx, in); err == nil {
		t.Fatal("code reuse")
	}
	if err := c.ConnectServer(ctx, 0); err != nil {
		t.Fatal(err)
	}
	duplicate, err := terminal.New(c.Identity(), x.key, send, h.bus.Now)
	if err != nil || !errors.Is(duplicate.ConnectServer(ctx, 0), terminal.Rejection{Code: device.Conflict}) {
		t.Fatal("live takeover")
	}
	previous := c.Generation()
	deadline := c.SessionDeadline()
	advance(time.Minute)
	if c.Renew(ctx) != nil || c.SessionDeadline() <= deadline || c.Generation() != previous {
		t.Fatal("renewal")
	}
	advance(16 * time.Minute)
	if v := h.currentDevice(t); v.Online || v.NodeAgent || v.AgentLastSeen == 0 {
		t.Fatal("expired connection exposed as active")
	}
	if c.ConnectServer(ctx, previous) != nil || c.Generation() <= previous {
		t.Fatal("idle reconnect")
	}
	previous = c.Generation()
	applyDevice(t, h.device, h.manager, deviceChange(h.node, h.currentDevice(t).Revision, "offline"))
	if c.Renew(ctx) == nil || c.ConnectServer(ctx, previous) == nil || h.currentDevice(t).Online {
		t.Fatal("forced disconnect undone")
	}
	if c.ConnectServer(ctx, 0) != nil {
		t.Fatal("explicit restart")
	}
	applyDevice(t, h.device, h.manager, deviceChange(h.node, h.currentDevice(t).Revision, "revoke"))
	if c.Renew(ctx) == nil || c.ConnectServer(ctx, 0) == nil {
		t.Fatal("revocation ignored")
	}
}

func TestHTTPSNodeRejectsNonServer(t *testing.T) {
	h := deviceOn(t, featureFixture(t, catalog.Bundle, nodes.Bundle, identity.Bundle, https.Bundle))
	send, _, _, _ := startChannel(t, h.roleLab)
	x := h.issue(t, false)
	c, _ := terminal.New(terminal.Identity{Capability: 1, KeyVersion: 1}, x.key, send, h.bus.Now)
	in := device.Enrollment{TypeID: h.node.TypeID, Space: h.space, Code: x.invite.Code, Server: true}
	if _, err := c.Enroll(t.Context(), in); err == nil {
		t.Fatal("non-server accepted")
	}
	in.Server = false
	if _, err := c.Enroll(t.Context(), in); err != nil || c.ConnectServer(t.Context(), 0) == nil || c.Connect(t.Context()) != nil {
		t.Fatal("ordinary device protocol")
	}
}
