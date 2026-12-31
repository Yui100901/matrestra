//go:build resources || complete

package host

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/internal/nodeagent"
	"github.com/Yui100901/matrestra/protocol/device"
)

// This takes more than 15 real minutes. The normal test suite also covers
// the same deadline with a controlled clock. Use a disposable loopback
// listener and temporary CLI state. No administrative port is required.
func TestNodeAgentLongOutage(t *testing.T) {
	if os.Getenv("MATRESTRA_NODE_LONG_OUTAGE") != "1" {
		t.Skip("set MATRESTRA_NODE_LONG_OUTAGE=1 and use -timeout 20m")
	}
	h := serverLab(t)
	h.bus.Now = time.Now
	cfg, pool := tlsFixture(t)
	_, origin, _, stop := startConfiguredChannel(t, h.roleLab, cfg, pool)
	cfg.DeviceListen = strings.TrimPrefix(origin, "https://")
	dir := filepath.Join(t.TempDir(), "agent")
	ctx, cancel := context.WithTimeout(t.Context(), device.SessionIdle+3*time.Minute)
	defer cancel()
	var b bytes.Buffer
	if err := nodeagent.Command(ctx, []string{"init", "--state", dir, "--origin", origin, "--ca", cfg.DeviceCert}, nil, &b); err != nil {
		t.Fatal(err)
	}
	invitation := applyDevice(t, h.device, h.manager, invite(h.node, 0, strings.Fields(b.String())[1], false))
	if err := nodeagent.Command(ctx, []string{"enroll", "--state", dir, "--space", h.space, "--type", h.node.TypeID, "--capability", "1", "--key-version", "1"}, strings.NewReader(invitation.Code), &b); err != nil {
		t.Fatal(err)
	}
	done, ready := make(chan struct{}), make(connected, 1)
	var result error
	go func() {
		defer close(done)
		result = nodeagent.Command(ctx, []string{"run", "--state", dir}, nil, ready)
	}()
	defer func() {
		cancel()
		<-done
		if result != nil {
			t.Error("runner", result)
		}
	}()
	awaitConnection := func() {
		t.Helper()
		select {
		case <-ready:
		case <-done:
			t.Fatal("runner ended before connecting")
		case <-time.After(90 * time.Second):
			t.Fatal("no connection within 90s")
		}
	}
	awaitConnection()
	before := h.currentDevice(t)
	if !before.Online || !before.NodeAgent {
		t.Fatal("missing initial agent")
	}
	stop()
	start := time.Now()
	t.Logf("listener closed, initial generation %d", before.Generation)
	select {
	case <-time.After(device.SessionIdle + 5*time.Second):
	case <-done:
		t.Fatal("runner ended during outage")
	}
	if v := h.currentDevice(t); v.Online || v.NodeAgent || v.AgentLastSeen != before.AgentLastSeen {
		t.Fatal("expired agent still shown as active")
	}
	restart := time.Now()
	startConfiguredChannel(t, h.roleLab, cfg, pool)
	awaitConnection()
	after := h.currentDevice(t)
	if !after.Online || !after.NodeAgent || after.ID != before.ID || after.Generation != before.Generation+1 || after.AgentLastSeen <= before.AgentLastSeen {
		t.Fatal("unexpected recovery identity")
	}
	t.Logf("offline %s, listener restart to reconnection %s, generation %d", restart.Sub(start), time.Since(restart), after.Generation)
}
