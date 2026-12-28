package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const pointLimit = 288
const eventLimit = 100

// History and timers never follow an endpoint or identity through a rebind.
func clearMetrics(ctx context.Context, tx *sql.Tx, space, id string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM ssh_inspections WHERE space_id=? AND node_id=?", space, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM ssh_metric_policies WHERE space_id=? AND node_id=?", space, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM ssh_metric_samples WHERE space_id=? AND node_id=?", space, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM ssh_metric_events WHERE space_id=? AND node_id=?", space, id); err != nil {
		return err
	}
	return nil
}

type metricPolicy struct {
	Config api.SSHMetricsSettings
	Actor  access.Subject
	Next   int64
	Job    string
}

func metricSettings(ctx context.Context, tx *sql.Tx, space string, ref api.SSHRef) (metricPolicy, error) {
	var v metricPolicy
	var cfg, actor []byte
	err := tx.QueryRowContext(ctx, "SELECT config,actor,next_at,job FROM ssh_metric_policies WHERE space_id=? AND node_id=?", space, ref.NodeID).Scan(&cfg, &actor, &v.Next, &v.Job)
	if errors.Is(err, sql.ErrNoRows) {
		v.Config = api.SSHMetricsSettings{Target: ref, IntervalSeconds: 60, Consecutive: 3,
			CPU: api.SSHMetricLimit{High: 90, Low: 75}, Memory: api.SSHMetricLimit{High: 90, Low: 80}, Disk: api.SSHMetricLimit{High: 85, Low: 80}}
		return v, nil
	}
	if err != nil {
		return v, err
	}
	if err = json.Unmarshal(cfg, &v.Config); err != nil {
		return v, err
	}
	if err = json.Unmarshal(actor, &v.Actor); err != nil {
		return v, err
	}
	if v.Config.Target != ref || v.Actor.Space != space {
		return v, access.ErrConflict
	}
	return v, nil
}

func validMetrics(v api.SSHMetricsSettings) bool {
	if v.IntervalSeconds < 30 || v.IntervalSeconds > 86400 || v.Consecutive < 1 || v.Consecutive > 10 {
		return false
	}
	for _, t := range []api.SSHMetricLimit{v.CPU, v.Memory, v.Disk} {
		if t.High > 99 || t.Low < 1 || t.Low >= t.High {
			return false
		}
	}
	return true
}

func (s *Service) metricAccess(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (api.NodeDetail, api.SSHBinding, error) {
	n, b, err := s.load(ctx, tx, a, id, "ssh.collect")
	if err != nil {
		return n, b, err
	}
	if b.State != "trusted" || b.Trusted != b.Observed || b.Trusted.Fingerprint == "" {
		return n, b, access.ErrConflict
	}
	versions, err := s.Vault.ConnectionVersions(ctx, tx, a.Space, b.CredentialID)
	if err != nil {
		return n, b, err
	}
	if versions[b.CredentialID] != b.Version {
		return n, b, access.ErrConflict
	}
	return n, b, nil
}

func (s *Service) Metrics(ctx context.Context, in api.NodeRef) (api.SSHMetrics, error) {
	var out api.SSHMetrics
	err := s.Run(ctx, "ssh.metrics", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		n, b, err := s.metricAccess(ctx, tx, a, in.ID)
		if err != nil {
			return err
		}
		policy, err := metricSettings(ctx, tx, a.Space, b.SSHRef)
		if err != nil {
			return err
		}
		out.Settings, out.NextAt = policy.Config, policy.Next
		out.CanManage = s.Background(ctx, tx, a, "ssh.manage", nodes.Scope(n.Node)) == nil
		var probe string
		if err := tx.QueryRowContext(ctx, "SELECT probe_status FROM ssh_bindings WHERE space_id=? AND node_id=? AND revision=?", a.Space, in.ID, b.Revision).Scan(&probe); err != nil {
			return err
		}
		if probe == "connected" {
			_, err = s.reference(ctx, tx, a, b)
			out.CanCollect = err == nil && s.Check(ctx, tx, "vault.use") == nil
		}
		detail := api.SSHDetail{Binding: b}
		if err := s.readSample(ctx, tx, a, &detail); err != nil {
			return err
		}
		out.Collection, out.Sample = detail.Collection, detail.Sample
		out.Inspections, err = readInspections(ctx, tx, a.Space, in.ID)
		if err != nil {
			return err
		}
		out.Inspections.CanInspect = out.CanCollect && s.Background(ctx, tx, a, "ssh.use", nodes.Scope(n.Node)) == nil
		if !out.Inspections.CanInspect {
			out.Inspections.Incidents = nil
		}
		out.Points, err = metricPoints(ctx, tx, a.Space, in.ID, 0, pointLimit)
		if err != nil {
			return err
		}
		slices.Reverse(out.Points)
		out.Events = []api.SSHMetricEvent{}
		rows, err := tx.QueryContext(ctx, "SELECT event,closed_at FROM ssh_metric_events WHERE space_id=? AND node_id=? ORDER BY closed_at=0 DESC,seq DESC LIMIT ?", a.Space, in.ID, eventLimit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var raw []byte
			var closed int64
			if err := rows.Scan(&raw, &closed); err != nil {
				return err
			}
			var event api.SSHMetricEvent
			if err := json.Unmarshal(raw, &event); err != nil {
				return err
			}
			event.ClosedAt = closed
			out.Events = append(out.Events, event)
		}
		return rows.Err()
	})
	if err != nil {
		return api.SSHMetrics{}, err
	}
	return out, nil
}

func (s *Service) MetricsSettings(ctx context.Context, in api.SSHMetricsSettings) (api.SSHMetrics, error) {
	if !validMetrics(in) {
		return api.SSHMetrics{}, access.ErrInvalid
	}
	id := in.Target.NodeID
	err := s.Run(ctx, "ssh.metrics_settings", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		n, b, err := s.load(ctx, tx, a, id, "ssh.collect")
		if err != nil {
			return err
		}
		if err := s.Background(ctx, tx, a, "ssh.manage", nodes.Scope(n.Node)); err != nil {
			return err
		}
		if b.SSHRef != in.Target || b.State != "trusted" || b.Observed != b.Trusted {
			return access.ErrConflict
		}
		current, err := metricSettings(ctx, tx, a.Space, in.Target)
		if err != nil {
			return err
		}
		if current.Config.Revision != in.Revision {
			return access.ErrConflict
		}
		now, next := s.Bus.Now().UnixMilli(), int64(0)
		if in.Enabled {
			if err := s.Check(ctx, tx, "vault.use"); err != nil {
				return err
			}
			if _, err := s.freeze(ctx, tx, a, id, "ssh.collect"); err != nil {
				return err
			}
			var probe string
			if err := tx.QueryRowContext(ctx, "SELECT probe_status FROM ssh_bindings WHERE space_id=? AND node_id=?", a.Space, id).Scan(&probe); err != nil {
				return err
			}
			if probe != "connected" {
				return access.ErrConflict
			}
			next = now
		}
		in.Revision++
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		actor, err := json.Marshal(a)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO ssh_metric_policies(space_id,node_id,revision,config,actor,next_at) VALUES(?,?,?,?,?,?)
 ON CONFLICT(space_id,node_id) DO UPDATE SET revision=excluded.revision,config=excluded.config,actor=excluded.actor,next_at=excluded.next_at,job=''`, a.Space, id, in.Revision, raw, actor, next)
		if err != nil {
			return err
		}
		// Policy changes end open episodes, but cannot invent recovery data.
		if _, err := tx.ExecContext(ctx, "UPDATE ssh_metric_events SET closed_at=? WHERE space_id=? AND node_id=? AND closed_at=0", now, a.Space, id); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "ssh.metrics_settings", id)
	})
	if err != nil {
		return api.SSHMetrics{}, err
	}
	return s.Metrics(ctx, api.NodeRef{ID: id})
}

func metricPoints(ctx context.Context, tx *sql.Tx, space, id string, revision int64, limit int) ([]api.SSHMetricPoint, error) {
	rows, err := tx.QueryContext(ctx, `SELECT sample FROM ssh_metric_samples WHERE space_id=? AND node_id=? AND (?=0 OR revision=?) ORDER BY seq DESC LIMIT ?`, space, id, revision, revision, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.SSHMetricPoint{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var point api.SSHMetricPoint
		if err := json.Unmarshal(raw, &point); err != nil {
			return nil, err
		}
		out = append(out, point)
	}
	return out, rows.Err()
}

func metricValue(p api.SSHMetricPoint, metric string) *float64 {
	if p.Usage == nil {
		return nil
	}
	switch metric {
	case "cpu":
		return p.Usage.CPU
	case "memory":
		return p.Usage.Memory
	case "disk":
		return p.Usage.Disk
	}
	return nil
}

func (s *Service) recordMetric(ctx context.Context, tx *sql.Tx, task attempt, out api.SSHCollection, sample *api.SSHServerSample) error {
	space, id := task.actor.Space, task.target.Binding.NodeID
	policy, err := metricSettings(ctx, tx, space, task.target.Binding.SSHRef)
	if err != nil {
		return err
	}
	p := api.SSHMetricPoint{At: s.Bus.Now().UnixMilli(), Status: out.Status}
	muted, err := s.scheduleInspection(ctx, tx, task, p.At, out, sample)
	if err != nil {
		return err
	}
	if muted && sample != nil {
		p.Status = "maintenance"
	}
	if sample != nil {
		p.Usage = usage(*sample)
		for _, d := range sample.Disks {
			if d.TotalBytes > 0 && p.Usage.Disk != nil && float64(d.UsedBytes)*100/float64(d.TotalBytes) == *p.Usage.Disk {
				p.Mount = d.Mount
				break
			}
		}
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	v := policy.Config
	details, err := json.Marshal(historyDetails(sample, task.resources))
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO ssh_metric_samples(space_id,node_id,revision,sample,observed_at,resources) VALUES(?,?,?,?,?,?)", space, id, v.Revision, raw, p.At, details); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM ssh_metric_samples WHERE seq IN (SELECT seq FROM ssh_metric_samples WHERE space_id=? AND node_id=? ORDER BY seq DESC LIMIT -1 OFFSET ?)`, space, id, historyLimit); err != nil {
		return err
	}
	if !v.Enabled || sample == nil || muted {
		return nil
	}
	points, err := metricPoints(ctx, tx, space, id, v.Revision, v.Consecutive)
	if err != nil {
		return err
	}
	for _, k := range []struct {
		name  string
		limit api.SSHMetricLimit
	}{{"cpu", v.CPU}, {"memory", v.Memory}, {"disk", v.Disk}} {
		current := metricValue(p, k.name)
		if current == nil {
			continue
		}
		var seq int64
		var data []byte
		err := tx.QueryRowContext(ctx, `SELECT seq,event FROM ssh_metric_events WHERE space_id=? AND node_id=? AND closed_at=0 AND json_extract(CAST(event AS TEXT),'$.metric')=?`, space, id, k.name).Scan(&seq, &data)
		if err == nil {
			var e api.SSHMetricEvent
			if err := json.Unmarshal(data, &e); err != nil {
				return err
			}
			recovered := recoveryValue(e, current, sample)
			if recovered == nil {
				continue
			}
			e.Recovered = recovered
			raw, err := json.Marshal(e)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE ssh_metric_events SET closed_at=?,event=? WHERE seq=?", p.At, raw, seq); err != nil {
				return err
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if !sustained(points, k.name, k.limit, v) {
			continue
		}
		e := api.SSHMetricEvent{ID: rand.Text(), Revision: v.Revision, Metric: k.name, Limit: k.limit, Consecutive: v.Consecutive, OpenedAt: p.At, Triggered: *current}
		if k.name == "disk" {
			e.Mount = p.Mount
		}
		raw, err := json.Marshal(e)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO ssh_metric_events(space_id,node_id,event) VALUES(?,?,?)", space, id, raw); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM ssh_metric_events WHERE seq IN (SELECT seq FROM ssh_metric_events WHERE space_id=? AND node_id=? AND closed_at>0 ORDER BY seq DESC LIMIT -1 OFFSET ?)`, space, id, eventLimit)
	return err
}

// An episode belongs to the original mount. The busiest mount may have
// changed or disappeared while the alert was active.
func recoveryValue(e api.SSHMetricEvent, current *float64, sample *api.SSHServerSample) *float64 {
	if e.Metric == "disk" {
		if slices.Contains(sample.Unavailable, "disks") {
			return nil
		}
		current = nil
		for _, d := range sample.Disks {
			if d.Mount == e.Mount && d.TotalBytes > 0 && d.UsedBytes >= 0 && d.UsedBytes <= d.TotalBytes {
				n := float64(d.UsedBytes) * 100 / float64(d.TotalBytes)
				current = &n
				break
			}
		}
	}
	if current == nil || *current >= float64(e.Limit.Low) {
		return nil
	}
	return current
}

func sustained(points []api.SSHMetricPoint, metric string, limit api.SSHMetricLimit, policy api.SSHMetricsSettings) bool {
	if len(points) < policy.Consecutive {
		return false
	}
	for i, p := range points {
		val := metricValue(p, metric)
		if p.Status == "maintenance" || val == nil || *val <= float64(limit.High) || metric == "disk" && p.Mount != points[0].Mount {
			return false
		}
		if i > 0 && points[i-1].At-p.At > int64(policy.IntervalSeconds)*2000 {
			return false
		}
	}
	return true
}
