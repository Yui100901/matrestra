package host

import (
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestSSHMetricInterface(t *testing.T) {
	addr, password, pin := systemHost(t, historyFixture("6.8"))
	h := setupSSHFeatures(t, addr, "operator", password, nil, "ssh.collect")
	h.observe(t, pin)
	h.applySSH(t, api.SSHChange{Action: "trust", Identity: h.binding.Observed})
	h.probe(t, "connected")
	ref := h.binding.SSHRef
	if _, err := h.svc.Collect(h.actor, ref); err != nil {
		t.Fatal(err)
	}
	_, reader, _ := h.operator(t, "metricreader", "nodes.read", "ssh.read", "ssh.collect")
	_, hidden, _ := h.operator(t, "bindingreader", "nodes.read", "ssh.read")
	rows, err := h.svc.Statuses(hidden)
	if err != nil || len(rows) != 1 || rows[0].RootDisk != nil || rows[0].Interface != "" ||
		rows[0].Monitor != "" || rows[0].RX != nil || rows[0].TX != nil {
		t.Fatal("usage disclosed without collection grant", rows, err)
	}
	rows, err = h.svc.Statuses(reader)
	if err != nil || len(rows) != 1 || rows[0].Monitor != "manual" || rows[0].Interface != "eth0" ||
		rows[0].RX == nil || *rows[0].RX != 128 || rows[0].TX == nil || *rows[0].TX != 3072 ||
		rows[0].RootDisk == nil || *rows[0].RootDisk != 10 || rows[0].Usage == nil || *rows[0].Usage.Disk != 60 {
		t.Fatal("network or root compared with wrong sample", rows, err)
	}
	change := api.SSHMetricInterfaceChange{Target: ref, Name: "lo"}
	if _, err = h.svc.MetricInterface(reader, change); !errors.Is(err, access.ErrDenied) {
		t.Fatal("viewer saved preference", err)
	}
	change.Name = "missing"
	if _, err = h.svc.MetricInterface(h.actor, change); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("accepted network absent from latest sample", err)
	}
	before, err := h.svc.Metrics(h.actor, api.NodeRef{ID: ref.NodeID})
	if err != nil {
		t.Fatal(err)
	}
	settings := before.Settings
	settings.Enabled = true
	before, err = h.svc.MetricsSettings(h.actor, settings)
	if err != nil {
		t.Fatal(err)
	}
	change.Name = "lo"
	saved, err := h.svc.MetricInterface(h.actor, change)
	if err != nil || saved.Revision != 1 || saved.Name != "lo" {
		t.Fatal("preference", saved, err)
	}
	if _, err = h.svc.MetricInterface(h.actor, change); !errors.Is(err, access.ErrConflict) {
		t.Fatal("accepted stale selection", err)
	}
	after, err := h.svc.Metrics(reader, api.NodeRef{ID: ref.NodeID})
	if err != nil || after.Preferred == nil || *after.Preferred != saved ||
		after.Settings != before.Settings || after.NextAt != before.NextAt {
		t.Fatal("display preference changed the policy", err)
	}
	rows, err = h.svc.Statuses(reader)
	if err != nil || len(rows) != 1 || rows[0].Interface != "lo" || rows[0].RX == nil || *rows[0].RX != 0 {
		t.Fatal("saved loopback preference lost", rows, err)
	}
	change.Name, change.Revision = "", saved.Revision
	cfg := h.config
	cfg.User = "replacement"
	h.applySSH(t, api.SSHChange{Action: "configure", Config: cfg})
	if _, err = h.svc.MetricInterface(h.actor, change); !errors.Is(err, access.ErrConflict) {
		t.Fatal("accepted prior SSH identity", err)
	}
	after, err = h.svc.Metrics(reader, api.NodeRef{ID: ref.NodeID})
	if err != nil || after.Preferred != nil || after.Sample != nil {
		t.Fatal("old readings followed the new identity", err)
	}
}
