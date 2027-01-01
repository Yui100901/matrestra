//go:build complete

package host

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/modules/notifications"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

func TestNotificationMountMail(t *testing.T) {
	observations, addr, password, pin := mountObservationHost(t)
	h := setupSSHFeatures(t, addr, "operator", password, []module.Bundle{notifications.Bundle}, "ssh.collect", "notifications.receive")
	h.observe(t, pin)
	h.applySSH(t, api.SSHChange{Action: "trust", Identity: h.binding.Observed})
	h.probe(t, "connected")
	m := mailFixture(t, h.roleLab)
	var ports featurePorts
	ports.shareServers(h.svc)
	ports.attachNotifications(m.service)
	target := h.binding.SSHRef
	settings, err := h.svc.Metrics(h.actor, api.NodeRef{ID: target.NodeID})
	if err != nil {
		t.Fatal(err)
	}
	config := settings.Settings
	config.Enabled, config.Consecutive = true, 1
	if _, err := h.svc.MetricsSettings(h.actor, config); err != nil {
		t.Fatal(err)
	}
	primary := m.verify(t, h.actor, "primary@example.org")
	later := m.verify(t, m.sender, "later@example.org")
	on, off := true, false
	if _, err = m.service.Preferences(m.sender, api.EmailPreferences{Revision: later.Revision, Mounts: &on}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("mounts without server read access", err)
	}
	choose := func(ctx context.Context, p api.EmailProfile, mounts *bool, level string) api.EmailProfile {
		t.Helper()
		out, err := m.service.Preferences(ctx, api.EmailPreferences{Revision: p.Revision, Mounts: mounts, Minimum: level})
		if err != nil || out.Mounts != (mounts != nil && *mounts || mounts == nil && p.Mounts) {
			t.Fatal("mount preference", err)
		}
		return out
	}
	primary = choose(h.actor, primary, &on, "normal")
	primary = choose(h.actor, primary, nil, "")
	me, err := m.s.Me(m.sender)
	if err != nil {
		t.Fatal(err)
	}
	role := h.create(t, "服务器容量", "nodes.read", "ssh.read", "ssh.collect")
	scope := nodes.Scope(api.Node{ID: target.NodeID, Kind: "server"})
	grant := h.bind(t, me.Member, role, scope)
	probe := func(one, two, id int) {
		t.Helper()
		observations <- fmt.Sprintf("linux\nkernel fixture\nboot 9d629f29-86e1-4d66-a42c-ed730a1e8546\nmount_id 1 8:1 /local-a\nmount_id %d 8:2 /local-b\nmounts\ndev 100 %d %d %d%% /local-a\ndev 100 %d %d %d%% /local-b\n",
			id, one, 100-one, one, two, 100-two, two)
		h.now = h.now.Add(time.Minute)
		if _, err := h.svc.Collect(h.actor, target); err != nil {
			t.Fatal(err)
		}
	}
	check := func(recipient string) {
		t.Helper()
		before := len(m.sent)
		m.tick(t)
		m.tick(t)
		if recipient == "" {
			if len(m.sent) != before {
				t.Fatal("unexpected mount alert", before, len(m.sent))
			}
			return
		}
		if len(m.sent) != before+1 || m.sent[before].To != recipient || m.sent[before].Kind != "mount" || m.sent[before].Code != "" {
			t.Fatal("wrong mount recipient or count", before, len(m.sent))
		}
	}
	// Two different filesystems open in one sample and recover separately.
	// A new subscriber cannot inherit the earlier opening.
	probe(96, 96, 2)
	check("primary@example.org")
	later = choose(m.sender, later, &on, "normal")
	probe(96, 97, 2)
	check("")
	probe(60, 97, 2)
	check("primary@example.org")
	probe(60, 60, 2)
	check("primary@example.org")

	primary = choose(h.actor, primary, nil, "failure")
	probe(60, 95, 2)
	check("later@example.org")
	// A replacement is not a recovered filesystem.
	probe(60, 60, 3)
	check("")
	later = choose(m.sender, later, nil, "warning")
	probe(95, 96, 3)
	check("later@example.org")
	probe(40, 40, 3)
	check("")

	// Replacing a grant even with an equivalent one must cancel a queued
	// message. No target lookup should open an SSH connection to do so.
	later = choose(m.sender, later, nil, "normal")
	probe(95, 96, 3)
	m.latest(t, m.sender, "queued")
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	h.bind(t, me.Member, role, scope)
	check("")
	m.latest(t, m.sender, "cancelled")
	probe(50, 60, 3)
	check("")
	probe(95, 93, 3)
	check("later@example.org")
	probe(50, 60, 3)
	check("later@example.org")
	probe(95, 93, 3)
	choose(m.sender, later, &off, "")
	check("")
	m.latest(t, m.sender, "cancelled")
	choose(h.actor, primary, &off, "")
}
