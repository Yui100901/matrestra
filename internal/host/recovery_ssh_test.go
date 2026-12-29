package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// The default policy exists only in memory. Also exercise retention while
// sampling is explicitly disabled, since the two clocks are independent.
func TestRecoverySnapshotSSH(t *testing.T) {
	for _, mode := range []string{"default", "retention", "paused"} {
		t.Run(mode, func(t *testing.T) {
			h, w := monitorFixture(t)
			node := h.binding.NodeID
			m, err := h.svc.Metrics(h.actor, api.NodeRef{ID: node})
			if err != nil {
				t.Fatal(err)
			}
			m.Settings.Enabled = true
			if _, err = h.svc.MetricsSettings(h.actor, m.Settings); err != nil {
				t.Fatal(err)
			}
			p, err := h.svc.MonitorPolicy(h.actor)
			if err != nil {
				t.Fatal(err)
			}
			if mode != "default" {
				p.Enabled = mode != "paused"
				p.RetentionDays, p.Concurrency = 1, 2
				p, err = h.svc.MonitorApply(h.actor, api.SSHMonitorApply{Policy: p})
				if err != nil {
					t.Fatal(err)
				}
			}
			at := h.now.UnixMilli()
			var space string
			if err = h.svc.Run(h.actor, "ssh.metrics", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
				space = a.Space
				_, err := tx.ExecContext(ctx, `INSERT INTO ssh_metric_samples(space_id,node_id,revision,observed_at,sample)
 VALUES(?,?,0,?,CAST(json_object('at',?,'status','timeout') AS BLOB))`, space, node, at, at)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			restore := recoverySnapshot(t, h.lab)
			clock := func() {
				t.Helper()
				runMonitorClock(t, h, w, "metrics_tick")
				runMonitorClock(t, h, w, "history_cleanup")
			}
			check := func(queued bool, samples int) {
				t.Helper()
				var job bool
				var count int
				if err := h.db.Read().QueryRow(`SELECT job<>'',(SELECT count(*) FROM ssh_metric_samples WHERE space_id=? AND node_id=?)
 FROM ssh_metric_policies WHERE space_id=? AND node_id=?`, space, node, space, node).Scan(&job, &count); err != nil {
					t.Fatal(err)
				}
				if job != queued || count != samples {
					t.Fatalf("scheduled=%v samples=%d, want %v/%d", job, count, queued, samples)
				}
			}
			h.now = h.now.Add(48 * time.Hour)
			clock()
			expected := 0
			if mode == "default" {
				expected = 1
			}
			check(p.Enabled, expected)
			r := restore()
			resumeRecovered(t, r)
			attachRecovered(t, h.roleLab, r)
			h.svc.Runtime = h.runtime()
			h.secrets.Runtime = h.runtime()
			w = work.NewWorker(r.bus)
			h.svc.RegisterMetrics(w)
			clock()
			check(false, 1)
			actor := mustLogin(t, h.s, "east", "operator", operatorProof().Password)
			if _, err = h.svc.MonitorApply(actor, api.SSHMonitorApply{Policy: p}); !errors.Is(err, access.ErrConflict) {
				t.Fatal("stale policy accepted", err)
			}
			held, err := h.svc.MonitorPolicy(actor)
			if err != nil || held.Enabled || held.RetentionDays != p.RetentionDays || held.Concurrency != p.Concurrency || held.Revision != p.Revision+1 || held.RetentionPaused != (p.RetentionDays > 0) {
				t.Fatal("held policy", held, err)
			}
			held.Enabled = mode != "paused"
			// Neither an older client nor a modified request can bypass the impact check.
			held.RetentionPaused = false
			apply := api.SSHMonitorApply{Policy: held}
			if held.RetentionDays > 0 {
				if _, err = h.svc.MonitorApply(actor, apply); err == nil {
					t.Fatal("resumed deletion without confirmation")
				}
				check(false, 1)
				impact, err := h.svc.MonitorPreview(actor, held)
				if err != nil || impact.Samples != 1 || impact.Servers != 1 {
					t.Fatal("unexpected preview", impact, err)
				}
				ticket, err := h.svc.MonitorReview(actor, impact)
				if err != nil {
					t.Fatal(err)
				}
				apply.Token = ticket.Token
			}
			saved, err := h.svc.MonitorApply(actor, apply)
			if err != nil || saved.RetentionPaused || saved.Enabled != held.Enabled {
				t.Fatal("resume", saved, err)
			}
			if mode == "paused" {
				// Retention can be restarted independently of background sampling.
				clock()
				check(false, 0)
				saved.Enabled = true
				if _, err = h.svc.MonitorApply(actor, api.SSHMonitorApply{Policy: saved}); err != nil {
					t.Fatal(err)
				}
			}
			clock()
			check(false, expected)
			h.now = h.now.Add(24 * time.Hour)
			clock()
			check(true, expected)
		})
	}
}
