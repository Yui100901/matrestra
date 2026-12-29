package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const monitorPermission = "ssh.monitor"

func monitorPolicy(ctx context.Context, tx *sql.Tx, space string) (api.SSHMonitorPolicy, error) {
	v := api.SSHMonitorPolicy{Enabled: true, Concurrency: 3}
	err := tx.QueryRowContext(ctx, `SELECT revision,enabled,concurrency,retention_days,
 retention_days>0 AND cleanup_at=0 FROM ssh_monitor_policies WHERE space_id=?`, space).
		Scan(&v.Revision, &v.Enabled, &v.Concurrency, &v.RetentionDays, &v.RetentionPaused)
	if errors.Is(err, sql.ErrNoRows) {
		return v, nil
	}
	return v, err
}

func (s *Service) MonitorPolicy(ctx context.Context) (api.SSHMonitorPolicy, error) {
	var out api.SSHMonitorPolicy
	err := s.Run(ctx, "ssh.monitor_policy", monitorPermission, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = monitorPolicy(ctx, tx, a.Space)
		return err
	})
	if err != nil {
		return api.SSHMonitorPolicy{}, err
	}
	return out, nil
}

func (s *Service) monitorImpact(ctx context.Context, tx *sql.Tx, space string, in api.SSHMonitorPolicy) (api.SSHMonitorImpact, error) {
	in.RetentionPaused = false
	out := api.SSHMonitorImpact{Policy: in}
	if in.RetentionDays < 0 || in.RetentionDays > 90 || in.Concurrency < 1 || in.Concurrency > 10 {
		return out, access.ErrInvalid
	}
	current, err := monitorPolicy(ctx, tx, space)
	if err != nil {
		return out, err
	}
	if current.Revision != in.Revision {
		return out, access.ErrConflict
	}
	// Reopening a suspended clock can delete old samples even when its
	// configured duration is unchanged. Only trust the persisted policy.
	if current.RetentionDays == in.RetentionDays && !current.RetentionPaused {
		return out, nil
	}
	var rows *sql.Rows
	if in.RetentionDays > 0 {
		out.Cutoff = historyCutoff(s.Bus.Now(), in.RetentionDays)
		rows, err = tx.QueryContext(ctx, `SELECT seq,node_id,observed_at FROM ssh_metric_samples
 WHERE space_id=? AND observed_at<? ORDER BY seq`, space, out.Cutoff)
	} else {
		rows, err = tx.QueryContext(ctx, `SELECT seq,node_id,observed_at FROM (
 SELECT seq,node_id,observed_at,row_number() OVER(PARTITION BY node_id ORDER BY seq DESC) AS position
 FROM ssh_metric_samples WHERE space_id=?) WHERE position>? ORDER BY seq`, space, historyLimit)
	}
	if err != nil {
		return out, err
	}
	defer rows.Close()
	servers := map[string]bool{}
	digest := sha256.New()
	for rows.Next() {
		var seq, at int64
		var node string
		if err = rows.Scan(&seq, &node, &at); err != nil {
			return out, err
		}
		out.Samples++
		servers[node] = true
		fmt.Fprintf(digest, "%d/%q/%d\n", seq, node, at)
	}
	out.Servers = int64(len(servers))
	if out.Samples > 0 {
		out.Stamp = hex.EncodeToString(digest.Sum(nil))
	}
	return out, rows.Err()
}

func (s *Service) MonitorPreview(ctx context.Context, in api.SSHMonitorPolicy) (api.SSHMonitorImpact, error) {
	var out api.SSHMonitorImpact
	err := s.Run(ctx, "ssh.monitor_preview", monitorPermission, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = s.monitorImpact(ctx, tx, a.Space, in)
		return err
	})
	if err != nil {
		return api.SSHMonitorImpact{}, err
	}
	return out, nil
}

func (s *Service) MonitorReview(ctx context.Context, in api.SSHMonitorImpact) (api.Ticket, error) {
	return s.Acknowledge(ctx, "ssh.monitor_apply", monitorPermission, func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		v, err := s.monitorImpact(ctx, tx, a.Space, in.Policy)
		if err != nil {
			return nil, err
		}
		if v.Samples == 0 || v != in {
			return nil, access.ErrConflict
		}
		return v, nil
	})
}

func (s *Service) MonitorApply(ctx context.Context, in api.SSHMonitorApply) (api.SSHMonitorPolicy, error) {
	v := in.Policy
	v.RetentionPaused = false
	err := s.Run(ctx, "ssh.monitor_apply", monitorPermission, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		impact, err := s.monitorImpact(ctx, tx, a.Space, v)
		if err != nil {
			return err
		}
		if impact.Samples > 0 || in.Token != "" {
			if err := s.ConsumeImpact(ctx, tx, in.Token, "ssh.monitor_apply", impact); err != nil {
				return err
			}
		}
		if impact.Samples > 0 {
			var result sql.Result
			if v.RetentionDays > 0 {
				result, err = tx.ExecContext(ctx, `DELETE FROM ssh_metric_samples WHERE space_id=? AND observed_at<?`, a.Space, impact.Cutoff)
			} else {
				result, err = tx.ExecContext(ctx, `DELETE FROM ssh_metric_samples WHERE seq IN (SELECT seq FROM (
 SELECT seq,row_number() OVER(PARTITION BY node_id ORDER BY seq DESC) AS position
 FROM ssh_metric_samples WHERE space_id=?) WHERE position>?)`, a.Space, historyLimit)
			}
			if err != nil {
				return err
			}
			if n, err := result.RowsAffected(); err != nil || n != impact.Samples {
				return access.ErrConflict
			}
		}
		if v.Enabled {
			current, err := monitorPolicy(ctx, tx, a.Space)
			if err != nil {
				return err
			}
			if !current.Enabled {
				if err := resumeSampling(ctx, tx, a.Space, s.Bus.Now().UnixMilli()); err != nil {
					return err
				}
			}
		}
		v.Revision++
		var cleanup int64
		if v.RetentionDays > 0 {
			cleanup = s.Bus.Now().Truncate(time.Hour).Add(time.Hour).UnixMilli()
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO ssh_monitor_policies(space_id,revision,enabled,concurrency,retention_days,cleanup_at)
 VALUES(?,?,?,?,?,?) ON CONFLICT(space_id) DO UPDATE SET revision=excluded.revision,enabled=excluded.enabled,
 concurrency=excluded.concurrency,retention_days=excluded.retention_days,cleanup_at=excluded.cleanup_at`,
			a.Space, v.Revision, v.Enabled, v.Concurrency, v.RetentionDays, cleanup)
		if err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "ssh.monitor_apply", a.Space)
	})
	if err != nil {
		return api.SSHMonitorPolicy{}, err
	}
	return v, nil
}
