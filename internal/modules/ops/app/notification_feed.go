package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// NotificationFeed reads only the current operator's retained run outcomes.
// A resumed run supersedes its pause. Its new revision has a fresh receipt.
func (s *Service) NotificationFeed(ctx context.Context, tx *sql.Tx, a access.Subject, p api.NotificationSubscription, emit func(api.NotificationItem)) error {
	allow, err := s.ScopeFilter(ctx, tx, "ops.read")
	if err != nil || !p.Operations {
		return err
	}
	files, err := s.ScopeFilter(ctx, tx, "ops.file_read")
	if err != nil && !errors.Is(err, access.ErrDenied) {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT snapshot FROM ops_runs
 WHERE space_id=? AND member=? AND status<>'running' ORDER BY started_at DESC,id LIMIT 200`, a.Space, a.Member)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		// Never expose file contents, output, commands or connection material.
		var r struct {
			Summary api.OpsSummary
			Frozen  struct {
				Change struct {
					Definition struct {
						Nodes []string
						Kind  string
					}
				}
				Hosts []struct{ Binding struct{ NodeID string } }
			}
		}
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			return err
		}
		v := r.Summary
		d := api.OpsDefinition{Nodes: r.Frozen.Change.Definition.Nodes, Kind: r.Frozen.Change.Definition.Kind}
		if v.Member != a.Member || len(d.Nodes) == 0 || !visible(allow, d) ||
			d.Kind == "read" && (files == nil || !visible(files, d)) {
			continue
		}
		if node := v.HostNode; node != "" {
			if len(r.Frozen.Hosts) != 1 || r.Frozen.Hosts[0].Binding.NodeID != node {
				continue
			}
			if err := s.readHost(ctx, tx, a, node); err != nil {
				if errors.Is(err, access.ErrDenied) {
					continue
				}
				return err
			}
		}
		item := api.NotificationItem{ID: strconv.FormatInt(v.Revision, 10), Source: "operations", Kind: v.Status,
			Target: v.ID, Name: v.Name, At: v.UpdatedAt, Targets: len(d.Nodes), Failed: v.Failed,
			Unconfirmed: v.Unconfirmed, Pending: v.Pending, Stopped: v.Stopped}
		switch v.Status {
		case "success":
			item.Level = "normal"
		case "paused":
			item.Level = "warning"
		case "failed", "review", "blocked":
			item.Level = "failure"
		default:
			continue
		}
		emit(item)
	}
	return rows.Err()
}
