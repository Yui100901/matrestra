package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Return only the window fields for current, authorized SSH connections.
// Inventory and credential versions are resolved once for the whole space.
func (s *Service) MaintenanceWindows(ctx context.Context) ([]api.SSHMaintenanceEntry, error) {
	out := []api.SSHMaintenanceEntry{}
	err := s.Run(ctx, "ssh.maintenance_windows", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		ctx = s.WithGrantReads(ctx, tx)
		list, err := s.Inventory(ctx, tx, a.Space)
		if err != nil {
			return err
		}
		versions, err := s.Vault.ConnectionVersions(ctx, tx, a.Space, "")
		if err != nil {
			return err
		}
		visible := map[string]api.Node{}
		for _, n := range list {
			if n.Kind != "server" {
				continue
			}
			scope := nodes.Scope(n)
			if s.Background(ctx, tx, a, "nodes.read", scope) == nil && s.Background(ctx, tx, a, "ssh.read", scope) == nil &&
				s.Background(ctx, tx, a, "ssh.collect", scope) == nil {
				visible[n.ID] = n
			}
		}
		rows, err := tx.QueryContext(ctx, `SELECT b.node_id,b.binding,
 json_object('revision',json_extract(CAST(i.state AS TEXT),'$.revision'),
 'maintenance',json_extract(CAST(i.state AS TEXT),'$.maintenance'),
 'windows',json_extract(CAST(i.state AS TEXT),'$.windows'))
 FROM ssh_bindings b LEFT JOIN ssh_inspections i ON i.space_id=b.space_id AND i.node_id=b.node_id
 WHERE b.space_id=? ORDER BY b.node_id`, a.Space)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			var raw, state []byte
			if err = rows.Scan(&id, &raw, &state); err != nil {
				return err
			}
			n, ok := visible[id]
			var b api.SSHBinding
			if !ok || json.Unmarshal(raw, &b) != nil || b.NodeID != id || b.NodeRevision != n.Revision || b.State != "trusted" ||
				b.Observed != b.Trusted || b.Trusted.Fingerprint == "" || versions[b.CredentialID] != b.Version {
				continue
			}
			var data api.SSHInspections
			if err = json.Unmarshal(state, &data); err != nil {
				return err
			}
			entry := api.SSHMaintenanceEntry{Target: b.SSHRef, Revision: data.Revision, Windows: []api.SSHMaintenance{},
				CanManage: s.Background(ctx, tx, a, "ssh.manage", nodes.Scope(n)) == nil}
			if data.Maintenance != nil {
				entry.Windows = append(entry.Windows, *data.Maintenance)
			}
			entry.Windows = append(entry.Windows, data.Windows...)
			out = append(out, entry)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) maintenanceGroup(ctx context.Context, tx *sql.Tx, a access.Subject, in api.SSHInspectionRequest) error {
	if in.GroupID == "" {
		if in.GroupRevision != 0 {
			return access.ErrInvalid
		}
		return nil
	}
	if in.Action != "maintenance" || in.GroupRevision <= 0 {
		return access.ErrInvalid
	}
	g, err := s.inspectionMembers(ctx, tx, a, in.GroupID)
	if err != nil {
		return err
	}
	if g.group.Revision != in.GroupRevision || len(g.bindings) != len(in.Targets) {
		return access.ErrConflict
	}
	for _, b := range g.bindings {
		if !slices.ContainsFunc(in.Targets, func(t api.SSHInspectionTarget) bool { return t.Target == b.SSHRef }) {
			return access.ErrConflict
		}
	}
	return nil
}

func maintenanceInEffect(v api.SSHInspections, now int64) bool {
	return maintenanceActive(v.Maintenance, now) || slices.ContainsFunc(v.Windows, func(m api.SSHMaintenance) bool {
		return maintenanceActive(&m, now)
	})
}

func changeWindow(v *api.SSHInspections, in api.SSHInspectionRequest, target api.SSHInspectionTarget, id string, now int64) (*api.SSHMaintenance, error) {
	if in.Action == "end" {
		m := v.Maintenance
		if target.WindowID != "" && (m == nil || m.ID != target.WindowID) {
			i := slices.IndexFunc(v.Windows, func(w api.SSHMaintenance) bool { return w.ID == target.WindowID })
			if i < 0 {
				return nil, access.ErrConflict
			}
			m = &v.Windows[i]
		}
		if m == nil || m.EndedAt != 0 || m.EndsAt <= now {
			return nil, access.ErrConflict
		}
		m.EndedAt = now
		return m, nil
	}
	// Preserve every outstanding window and the most recent completed ones.
	// Overlap is opt-in and guarded by the same inspection revision as preview.
	existing := v.Windows
	if v.Maintenance != nil {
		existing = append([]api.SSHMaintenance{*v.Maintenance}, existing...)
	}
	keep := make([]api.SSHMaintenance, 0, len(existing))
	pending, ended := 0, 0
	for _, m := range existing {
		if m.EndedAt == 0 && m.EndsAt > now {
			pending++
			if pending >= inspectionLimit || !in.AllowOverlap && m.StartsAt < in.EndsAt && in.StartsAt < m.EndsAt {
				return nil, access.ErrConflict
			}
		} else {
			ended++
			if ended > inspectionLimit {
				continue
			}
		}
		keep = append(keep, m)
	}
	v.Windows = keep
	v.Maintenance = &api.SSHMaintenance{ID: id, StartsAt: in.StartsAt, EndsAt: in.EndsAt, Reason: in.Reason, ServiceCount: len(target.Services)}
	return v.Maintenance, nil
}
