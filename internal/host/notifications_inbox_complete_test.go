//go:build complete

package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/modules/notifications"
	mail "github.com/Yui100901/matrestra/internal/modules/notifications/app"
	vaultapp "github.com/Yui100901/matrestra/internal/modules/vault/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

// No channel, email address or verification has been configured.
func inboxFixture(t *testing.T, h *roleLab, ports featurePorts) *mail.Service {
	t.Helper()
	v, err := vaultapp.New(h.runtime(), h.keyFor(t, vaultapp.KeyPurpose))
	if err != nil {
		t.Fatal(err)
	}
	s, err := mail.New(h.runtime(), v, h.keyFor(t, mail.KeyPurpose))
	if err != nil {
		t.Fatal(err)
	}
	ports.attachNotifications(s)
	return s
}

func TestNotificationInboxRuns(t *testing.T) {
	r := operations(t, notifications.Bundle)
	s := inboxFixture(t, r.roleLab, featurePorts{ops: r.svc})
	actor, err := r.s.Me(r.actor)
	if err != nil {
		t.Fatal(err)
	}
	q := api.NotificationInboxQuery{}
	if _, err = s.Inbox(r.actor, q); !errors.Is(err, access.ErrDenied) {
		t.Fatal("inbox without grant", err)
	}
	r.bind(t, actor.Member, r.create(t, "收件箱", "notifications.receive"), domain.Whole)
	_, reader, _ := r.operator(t, "listener", "notifications.receive", "ops.read")
	d := sampleOps()
	d.Nodes, d.Batches = []string{"a", "b"}, []int{2}
	id := applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: d}).RunID
	if page, err := s.Inbox(r.actor, q); err != nil || page.Total != 0 {
		t.Fatal("running", page, err)
	}
	r.cycle(t, id)
	page, err := s.Inbox(r.actor, q)
	if err != nil || page.Unread != 1 || len(page.Items) != 1 || page.Items[0].Kind != "success" || page.Items[0].Targets != 2 || page.Items[0].Target != id {
		t.Fatal("success", page, err)
	}
	raw, _ := json.Marshal(page)
	if strings.Contains(string(raw), "uptime") || strings.Contains(string(raw), "token") {
		t.Fatal("command or output leaked")
	}
	old := page.Items[0].ID
	if other, err := s.Inbox(reader, q); err != nil || other.Total != 0 {
		t.Fatal("another operator", other, err)
	}
	r.fail = "a"
	id = applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: d}).RunID
	r.cycle(t, id)
	page, err = s.ReadNotifications(r.actor, api.NotificationRead{IDs: []string{old}, Query: api.NotificationInboxQuery{State: "unread"}})
	if err != nil || page.Unread != 1 || page.Total != 2 || len(page.Items) != 1 || page.Items[0].Level != "failure" || page.Items[0].Failed != 1 {
		t.Fatal("new arrivals must stay unread", page, err)
	}
	request := api.NotificationRead{IDs: []string{page.Items[0].ID}}
	if err = r.s.Withdraw(r.admin, withdraw(r.binding)); err != nil {
		t.Fatal(err)
	}
	r.bind(t, actor.Member, r.create(t, "单机可见", "ops.read"), nodes.Scope(api.Node{ID: "a", Kind: "server"}))
	if page, err = s.Inbox(r.actor, q); err != nil || page.Total != 0 || page.Unread != 0 {
		t.Fatal("partial scope", page, err)
	}
	if _, err = s.ReadNotifications(r.actor, request); !errors.Is(err, access.ErrDenied) {
		t.Fatal("stale mark", err)
	}
}

func TestNotificationInboxServer(t *testing.T) {
	addr, password, pin := systemHost(t, historyFixture("6.8"))
	h := setupSSHFeatures(t, addr, "operator", password, []module.Bundle{notifications.Bundle}, "ssh.collect", "notifications.receive")
	h.observe(t, pin)
	h.applySSH(t, api.SSHChange{Action: "trust", Identity: h.binding.Observed})
	s := inboxFixture(t, h.roleLab, featurePorts{})
	node := h.binding.NodeID
	err := h.s.Run(h.actor, "fixture", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		for i, status := range []string{"ready", "unreachable", "timeout", "maintenance", "authentication_failed", "interrupted", "partial", "ready"} {
			at := int64(100 + i)
			raw, _ := json.Marshal(api.SSHMetricPoint{At: at, Status: status})
			if _, err := tx.ExecContext(ctx, "INSERT INTO ssh_metric_samples(space_id,node_id,revision,sample,observed_at) VALUES(?,?,1,?,?)", a.Space, node, raw, at); err != nil {
				return err
			}
		}
		zero := float64(0)
		for _, mount := range []string{"/", "/srv"} {
			e := api.SSHMetricEvent{ID: "episode-" + mount, Metric: "disk", Mount: mount, OpenedAt: 110, Triggered: 98, Limit: api.SSHMetricLimit{Low: 75, High: 90}}
			if mount == "/" {
				e.Recovered = &zero
			}
			raw, _ := json.Marshal(e)
			if _, err := tx.ExecContext(ctx, "INSERT INTO ssh_metric_events(space_id,node_id,closed_at,event) VALUES(?,?,120,?)", a.Space, node, raw); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	member, reader, _ := h.operator(t, "viewer", "notifications.receive")
	q := api.NotificationInboxQuery{}
	if page, err := s.Inbox(reader, q); err != nil || page.Total != 0 || len(page.Sources) != 0 {
		t.Fatal("no object access", page, err)
	}
	grant := h.bind(t, member, h.create(t, "查看采样", "nodes.read", "ssh.read", "ssh.collect"), nodes.Scope(api.Node{ID: node, Kind: "server"}))
	page, err := s.Inbox(reader, q)
	if err != nil || page.Total != 5 || page.Unread != 5 || len(page.Items) != 5 || page.Items[0].Kind != "recovered" || page.Items[0].Mount != "/" || page.Items[3].At != 106 || page.Items[4].Kind != "unreachable" {
		t.Fatal("server changes", page, err)
	}
	mark := api.NotificationRead{IDs: []string{page.Items[0].ID, "unknown"}}
	if _, err = s.ReadNotifications(reader, mark); !errors.Is(err, access.ErrDenied) {
		t.Fatal("forged key", err)
	}
	if page, err = s.Inbox(reader, q); err != nil || page.Unread != 5 {
		t.Fatal("partial transaction", page, err)
	}
	mark.IDs = mark.IDs[:1]
	for range 2 {
		if page, err = s.ReadNotifications(reader, mark); err != nil || page.Unread != 4 || page.Items[0].ReadAt == 0 {
			t.Fatal("idempotent read", page, err)
		}
	}
	if page, err = s.Inbox(h.actor, q); err != nil || page.Unread != 5 {
		t.Fatal("member receipt isolation", page, err)
	}
	p := page.Subscription
	p.Minimum = "warning"
	page, err = s.Subscribe(reader, p)
	if err != nil || page.Total != 3 || page.Unread != 3 {
		t.Fatal("severity", page, err)
	}
	if _, err = s.Subscribe(reader, p); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale preferences", err)
	}
	p = page.Subscription
	p.Mounts = false
	page, err = s.Subscribe(reader, p)
	if err != nil || page.Total != 1 || page.Items[0].Level != "failure" {
		t.Fatal("source", page, err)
	}
	mark.IDs = []string{page.Items[0].ID}
	if err = h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	if page, err = s.Inbox(reader, q); err != nil || page.Unread != 0 || page.Total != 0 {
		t.Fatal("revocation", page, err)
	}
	if _, err = s.ReadNotifications(reader, mark); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked mark", err)
	}
	h.changeSecret(t, api.VaultChange{Action: "rotate"}, "changed-fixture-password")
	if page, err = s.Inbox(h.actor, q); err != nil || page.Total != 0 {
		t.Fatal("stale credential", page, err)
	}
}
