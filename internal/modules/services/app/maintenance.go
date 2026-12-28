package app

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// MaintenanceTarget checks the exact address, not just the parent service.
func (s *Service) MaintenanceTarget(ctx context.Context, tx *sql.Tx, a access.Subject, server api.SSHRef, target api.ServiceRef) error {
	if s.Bus.Require(ctx, tx, "services") != nil {
		return access.ErrDenied
	}
	for _, point := range []string{"services.read", "services.manage"} {
		if err := s.Background(ctx, tx, a, point, contract.Scope(target.ID)); err != nil {
			return err
		}
	}
	v, err := get(ctx, tx, a.Space, target.ID)
	if err != nil {
		return err
	}
	if v.policy.Revision != target.Revision {
		return access.ErrConflict
	}
	for _, addr := range v.policy.Addresses {
		if addr.ID == target.AddressID && addr.Source == "ssh" && addr.Target == server.NodeID && addr.SourceRevision == server.Revision {
			return nil
		}
	}
	return access.ErrConflict
}

func (s *Service) MaintenanceOptions(ctx context.Context, tx *sql.Tx, a access.Subject, servers map[string]api.SSHRef) ([]api.SSHMaintenanceMatch, error) {
	out := []api.SSHMaintenanceMatch{}
	if s.Bus.Require(ctx, tx, "services") != nil {
		return out, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT policy FROM service_records WHERE space_id=? ORDER BY id`, a.Space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var p api.ServicePolicy
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		for _, addr := range p.Addresses {
			server, ok := servers[addr.Target]
			if !ok || addr.Source != "ssh" || addr.SourceRevision != server.Revision {
				continue
			}
			if s.Background(ctx, tx, a, "services.read", contract.Scope(p.ID)) != nil {
				continue
			}
			out = append(out, api.SSHMaintenanceMatch{ServerID: server.NodeID, Name: p.Name, Address: addr.Label,
				Target: api.ServiceRef{ID: p.ID, AddressID: addr.ID, Revision: p.Revision}, CanManage: s.Background(ctx, tx, a, "services.manage", contract.Scope(p.ID)) == nil})
		}
	}
	return out, rows.Err()
}
