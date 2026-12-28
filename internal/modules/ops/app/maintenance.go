package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

// MaintenanceTasks follows the personal task list's ownership and whole-plan
// authorization rules. Never export a definition, SSH binding or run output.
func (s *Service) MaintenanceTasks(ctx context.Context, tx *sql.Tx, a access.Subject, servers map[string]api.SSHRef, start, end int64) ([]api.SSHMaintenanceTask, error) {
	allow, err := s.ScopeFilter(ctx, tx, "ops.read")
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT snapshot FROM ops_runs
 WHERE space_id=? AND member=? AND status='running' ORDER BY started_at DESC,id`, a.Space, a.Member)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tasks []api.SSHMaintenanceTask
	for rows.Next() {
		r, err := read[run](rows)
		if err != nil {
			return nil, err
		}
		if r.Summary.Member != a.Member || r.Summary.Status != "running" {
			continue
		}
		matched := maintenanceServers(r.Frozen, a, allow, servers)
		var pending, active []string
		for i, v := range r.Results {
			if !slices.Contains(matched, v.Node) {
				continue
			}
			switch {
			case v.Status == "inflight":
				active = append(active, v.Node)
			case (v.Batch > r.AfterBatch || slices.Contains(r.Active, i)) && domain.Eligible(v, r.Retry):
				pending = append(pending, v.Node)
			}
		}
		for _, state := range []struct {
			status string
			nodes  []string
		}{{"inflight", active}, {"pending", pending}} {
			if len(state.nodes) > 0 {
				tasks = append(tasks, api.SSHMaintenanceTask{ID: r.Summary.ID, Name: sanitize.Redact(r.Summary.Name),
					Servers: state.nodes, At: r.Summary.StartedAt, Status: state.status})
			}
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows, err = tx.QueryContext(ctx, `SELECT snapshot,next_at FROM ops_plans
 WHERE space_id=? AND member=? AND next_at>0 ORDER BY next_at,id`, a.Space, a.Member)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var next int64
		var f snapshot
		if err := rows.Scan(&raw, &next); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &f); err != nil {
			return nil, err
		}
		d := f.Change.Definition
		matched := maintenanceServers(f, a, allow, servers)
		if len(matched) == 0 || d.Cron == "" {
			continue
		}
		v := api.SSHMaintenanceTask{ID: d.ID, Name: sanitize.Redact(d.Name), Servers: matched, Status: "scheduled", At: next}
		// Match [start, end). Anchoring to the persisted due instant keeps
		// elapsed intervals in phase even when many earlier ticks are skipped.
		if next < end {
			at := next
			if next < start {
				at, err = domain.NextStart(d.Cron, d.Zone, next, start-1)
				if err != nil {
					return nil, err
				}
			}
			if at >= start && at < end {
				v.WindowAt = at
			}
		}
		tasks = append(tasks, v)
	}
	return tasks, rows.Err()
}

func maintenanceServers(f snapshot, a access.Subject, allow access.Filter, servers map[string]api.SSHRef) []string {
	d := f.Change.Definition
	if f.Actor.Space != a.Space || f.Actor.Member != a.Member || !visible(allow, d) {
		return nil
	}
	var out []string
	for _, t := range f.Targets {
		ref, selected := servers[t.Node]
		if selected && t.NodeRevision == ref.NodeRevision && t.BindingRevision == ref.Revision && slices.Contains(d.Nodes, t.Node) {
			out = append(out, t.Node)
		}
	}
	return out
}
