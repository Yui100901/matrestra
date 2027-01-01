package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// MountStamp uses the same local checks as the metrics page, without
// contacting a server. Never move an intent across a rebind, policy edit,
// credential rotation or replacement grant.
func (s *Service) MountStamp(ctx context.Context, tx *sql.Tx, a access.Subject, id, _ string) (string, error) {
	if err := s.Bus.Require(ctx, tx, "ssh"); err != nil {
		return "", err
	}
	n, b, err := s.metricAccess(ctx, tx, a, id)
	if err != nil {
		return "", err
	}
	if n.Retired {
		return "", access.ErrDenied
	}
	policy, err := metricSettings(ctx, tx, a.Space, b.SSHRef)
	if err != nil {
		return "", err
	}
	if !policy.Config.Enabled {
		return "", access.ErrDenied
	}
	scope := nodes.Scope(n.Node)
	stamp, err := s.GrantStamp(ctx, tx, a,
		access.ObjectCheck{Point: "nodes.read", Target: scope},
		access.ObjectCheck{Point: "ssh.read", Target: scope},
		access.ObjectCheck{Point: "ssh.collect", Target: scope})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s.%d.%d.%d.%d", stamp, b.NodeRevision, b.Revision, b.Version, policy.Config.Revision), nil
}

// NotificationFeed is local and read-only. Use the same live grant, binding
// identity and credential version checks as the metrics detail page.
func (s *Service) NotificationFeed(ctx context.Context, tx *sql.Tx, a access.Subject, p api.NotificationSubscription, emit func(api.NotificationItem)) error {
	allow, err := s.ScopeFilter(ctx, tx, "ssh.collect")
	if err != nil || !p.Connection && !p.Mounts {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT node_id FROM ssh_bindings b WHERE space_id=? AND
 ((? AND EXISTS (SELECT 1 FROM ssh_metric_samples s WHERE s.space_id=b.space_id AND s.node_id=b.node_id))
 OR (? AND EXISTS (SELECT 1 FROM ssh_metric_events e WHERE e.space_id=b.space_id AND e.node_id=b.node_id)))`, a.Space, p.Connection, p.Mounts)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		if !allow(nodes.Scope(api.Node{ID: id, Kind: "server"})) {
			continue
		}
		n, b, err := s.metricAccess(ctx, tx, a, id)
		if errors.Is(err, access.ErrDenied) || errors.Is(err, access.ErrConflict) {
			continue
		}
		if err != nil {
			return err
		}
		if n.Retired {
			continue
		}
		if p.Connection {
			// One older point distinguishes a continuing outage at the
			// edge of the visible history from a new transition.
			points, err := metricPoints(ctx, tx, a.Space, id, 0, pointLimit+1)
			if err != nil {
				return err
			}
			connectionChanges(n.Node, b.Revision, points, emit)
		}
		if p.Mounts {
			if err := mountChanges(ctx, tx, a.Space, n.Node, emit); err != nil {
				return err
			}
		}
	}
	return rows.Err()
}

func connectionChanges(n api.Node, revision int64, points []api.SSHMetricPoint, emit func(api.NotificationItem)) {
	offline := false
	for i := len(points) - 1; i >= 0; i-- {
		p := points[i]
		v := api.NotificationItem{Source: "connection", Target: n.ID, Name: n.Name, At: p.At}
		switch p.Status {
		case "unreachable", "timeout":
			if offline {
				continue
			}
			offline, v.Kind, v.Level = true, p.Status, "failure"
		case "ready", "partial":
			if !offline {
				continue
			}
			offline, v.Kind, v.Level = false, "recovered", "normal"
		default:
			// Maintenance, authentication failures and interrupted jobs
			// establish neither an outage nor a recovery.
			continue
		}
		if i < pointLimit {
			v.ID = strconv.FormatInt(revision, 10) + "/" + strconv.FormatInt(p.At, 10)
			emit(v)
		}
	}
}

func mountChanges(ctx context.Context, tx *sql.Tx, space string, n api.Node, emit func(api.NotificationItem)) error {
	rows, err := tx.QueryContext(ctx, `SELECT event,closed_at FROM ssh_metric_events WHERE space_id=? AND node_id=?
 AND json_extract(CAST(event AS TEXT),'$.metric')='disk' ORDER BY closed_at=0 DESC,seq DESC LIMIT ?`, space, n.ID, eventReadLimit)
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
		var e api.SSHMetricEvent
		if err := json.Unmarshal(raw, &e); err != nil {
			return err
		}
		v := api.NotificationItem{ID: e.ID, Source: "mounts", Kind: "high", Level: "warning", Target: n.ID, Name: n.Name,
			At: e.OpenedAt, Mount: e.Mount, Usage: e.Triggered, Threshold: e.Limit.High}
		emit(v)
		// A changed policy or replaced mount can close an episode without
		// the original filesystem ever returning below its threshold.
		if closed > 0 && e.Recovered != nil {
			v.Kind, v.Level, v.At, v.Usage, v.Threshold = "recovered", "normal", closed, *e.Recovered, e.Limit.Low
			emit(v)
		}
	}
	return rows.Err()
}
