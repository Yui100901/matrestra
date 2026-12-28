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

func monitorFixture(t *testing.T) (*sshLab, *work.Worker) {
	t.Helper()
	addr, password, pin := systemHost(t, historyFixture("6.8"))
	h := setupSSHFeatures(t, addr, "operator", password, nil, "ssh.collect", "ssh.monitor")
	h.observe(t, pin)
	h.applySSH(t, api.SSHChange{Action: "trust", Identity: h.binding.Observed})
	h.probe(t, "connected")
	w := work.NewWorker(h.bus)
	h.svc.RegisterMetrics(w)
	return h, w
}

func runMonitorClock(t *testing.T, h *sshLab, w *work.Worker, name string) {
	t.Helper()
	command, err := w.Handlers[work.Route{Module: "ssh", Name: name}](t.Context(), work.Job{})
	if err != nil {
		t.Fatal(err)
	}
	if err = h.db.Write(t.Context(), command); err != nil {
		t.Fatal(err)
	}
}

func TestSSHMonitorPolicy(t *testing.T) {
	h, w := monitorFixture(t)
	s, actor := h.svc, h.actor
	ref := api.NodeRef{ID: h.binding.NodeID}
	_, limited, _ := h.operator(t, "singlemonitor", "nodes.read", "ssh.read", "ssh.manage", "ssh.collect")
	p, err := s.MonitorPolicy(actor)
	if err != nil || p.Concurrency != 3 || !p.Enabled || p.Revision != 0 || p.RetentionDays != 0 {
		t.Fatal("defaults", p, err)
	}
	if _, err := s.MonitorApply(limited, api.SSHMonitorApply{Policy: p}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("single-host manager changed space policy", err)
	}
	p.Concurrency = 11
	if _, err := s.MonitorPreview(actor, p); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("invalid concurrency", err)
	}
	m, err := s.Metrics(actor, ref)
	if err != nil {
		t.Fatal(err)
	}
	m.Settings.Enabled = true
	if _, err := s.MetricsSettings(actor, m.Settings); err != nil {
		t.Fatal(err)
	}
	runMonitorClock(t, h, w, "metrics_tick")
	job, err := h.bus.Claim(t.Context(), "monitor", time.Minute)
	if err != nil || job.Kind != "metrics_collect" {
		t.Fatal("expected queued collector", job.Kind, err)
	}
	p.Concurrency, p.Enabled = 1, false
	paused, err := s.MonitorApply(actor, api.SSHMonitorApply{Policy: p})
	if err != nil || paused.Enabled || paused.Revision != 1 {
		t.Fatal("pause without credentials", paused, err)
	}
	if _, err := s.MonitorApply(actor, api.SSHMonitorApply{Policy: p}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale settings accepted", err)
	}
	cmd, err := w.Handlers[work.Route{Module: "ssh", Name: job.Kind}](t.Context(), job)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.bus.Finish(t.Context(), job, cmd); err != nil {
		t.Fatal(err)
	}
	m, err = s.Metrics(actor, ref)
	if err != nil || m.Monitor == nil || *m.Monitor != paused || !m.Settings.Enabled || m.NextAt == 0 || m.Collection != nil {
		t.Fatal("queued job ran or lost its individual timer", err)
	}
	h.now = h.now.Add(time.Minute)
	runMonitorClock(t, h, w, "metrics_tick")
	err = s.Run(actor, "ssh.metrics", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var scheduled bool
		if err := tx.QueryRowContext(ctx, "SELECT job<>'' FROM ssh_metric_policies WHERE space_id=? AND node_id=?", a.Space, ref.ID).Scan(&scheduled); err != nil {
			return err
		}
		if scheduled {
			return errors.New("paused space enqueued a new job")
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO ssh_bindings(space_id,node_id,revision,binding,collection_status,attempted_at)
 VALUES(?,'other',1,X'','running',?)`, a.Space, h.now.UnixMilli())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Collect(actor, h.binding.SSHRef); !errors.Is(err, access.ErrLimit) {
		t.Fatal("concurrency cap", err)
	}
	h.now = h.now.Add(time.Minute)
	if _, err := s.Collect(actor, h.binding.SSHRef); err != nil {
		t.Fatal("manual sample blocked after expired lease", err)
	}
	paused.Enabled = true
	if _, err = s.MonitorApply(actor, api.SSHMonitorApply{Policy: paused}); err != nil {
		t.Fatal(err)
	}
	m, err = s.Metrics(actor, ref)
	if err != nil || m.NextAt <= h.now.UnixMilli() || m.Settings.Revision != 1 {
		t.Fatal("resume did not skip missed cycles", err)
	}
}

func TestSSHMonitorRetention(t *testing.T) {
	h, w := monitorFixture(t)
	s, actor := h.svc, h.actor
	old, recent := h.now.Add(-48*time.Hour).UnixMilli(), h.now.UnixMilli()
	run := func(command func(context.Context, *sql.Tx, string, string) error) {
		t.Helper()
		err := s.Run(actor, "ssh.metrics", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
			return command(ctx, tx, a.Space, h.binding.NodeID)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	run(func(ctx context.Context, tx *sql.Tx, space, node string) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO ssh_metric_samples(space_id,node_id,revision,observed_at,sample)
 VALUES(?,?,0,?,CAST(json_object('at',?,'status','timeout') AS BLOB)),
 (?,?,0,?,CAST(json_object('at',?,'status','timeout') AS BLOB)),
 ('other',?,0,?,X'7b7d')`, space, node, old, old, space, node, recent, recent, node, old)
		return err
	})
	p, err := s.MonitorApply(actor, api.SSHMonitorApply{Policy: api.SSHMonitorPolicy{Concurrency: 3, Enabled: true, RetentionDays: 7}})
	if err != nil {
		t.Fatal("non-destructive change", err)
	}
	request := api.SSHHistoryRequest{Target: h.binding.SSHRef, Until: old, Hours: 1}
	if out, err := s.History(actor, request); err != nil || len(out.Points) != 1 || out.Points[0].At != old {
		t.Fatal("historical window", out, err)
	}
	p.RetentionDays = 1
	preview := func() (api.SSHMonitorImpact, api.Ticket) {
		t.Helper()
		v, err := s.MonitorPreview(actor, p)
		if err != nil || v.Servers != 1 || v.Samples != 1 || v.Stamp == "" {
			t.Fatal("impact", v, err)
		}
		ticket, err := s.MonitorReview(actor, v)
		if err != nil || ticket.Token == "" {
			t.Fatal("review", err)
		}
		return v, ticket
	}
	first, ticket := preview()
	if _, err := s.MonitorApply(actor, api.SSHMonitorApply{Policy: p}); err == nil {
		t.Fatal("deleted history without confirmation")
	}
	run(func(ctx context.Context, tx *sql.Tx, space, node string) error {
		_, err := tx.ExecContext(ctx, "UPDATE ssh_metric_samples SET observed_at=observed_at+1 WHERE space_id=? AND node_id=? AND observed_at=?", space, node, old)
		return err
	})
	if _, err := s.MonitorReview(actor, first); !errors.Is(err, access.ErrConflict) {
		t.Fatal("old preview accepted despite different rows", err)
	}
	if _, err := s.MonitorApply(actor, api.SSHMonitorApply{Policy: p, Token: ticket.Token}); err == nil {
		t.Fatal("stale review accepted")
	}
	_, ticket = preview()
	p, err = s.MonitorApply(actor, api.SSHMonitorApply{Policy: p, Token: ticket.Token})
	if err != nil {
		t.Fatal("apply confirmed retention", err)
	}
	request.Until, request.Hours = 0, 0
	if out, err := s.History(actor, request); err != nil || len(out.Points) != 1 || out.Points[0].At != recent {
		t.Fatal("unexpected cleanup", out, err)
	}
	h.now = h.now.Add(2 * 24 * time.Hour)
	runMonitorClock(t, h, w, "history_cleanup")
	// The background clock outlived the original browser session.
	actor = mustLogin(t, h.s, "east", "operator", testSecret+"-rotated")
	if m, err := s.Metrics(actor, api.NodeRef{ID: h.binding.NodeID}); err != nil || len(m.Points) != 0 {
		t.Fatal("inactive host did not expire", err)
	}
	run(func(ctx context.Context, tx *sql.Tx, space, node string) error {
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM ssh_metric_samples WHERE space_id='other'").Scan(&count); err != nil || count != 1 {
			return errors.New("cleanup crossed space boundary")
		}
		_, err := tx.ExecContext(ctx, `WITH RECURSIVE nums(space,node,n) AS (VALUES(?,?,1) UNION ALL SELECT space,node,n+1 FROM nums WHERE n<3201)
 INSERT INTO ssh_metric_samples(space_id,node_id,revision,observed_at,sample) SELECT space,node,0,?,X'7b7d' FROM nums`, space, node, h.now.UnixMilli())
		return err
	})
	p.RetentionDays = 0
	_, ticket = preview()
	if _, err := s.MonitorApply(actor, api.SSHMonitorApply{Policy: p, Token: ticket.Token}); err != nil {
		t.Fatal("legacy count retention", err)
	}
}
