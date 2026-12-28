package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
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
	now := s.Bus.Now().UnixMilli()
	for rows.Next() {
		var raw []byte
		var p api.ServicePolicy
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		var alternatives []api.SSHMaintenanceAlternative
		checked, manage := false, false
		for _, addr := range p.Addresses {
			server, ok := servers[addr.Target]
			if !ok || addr.Source != "ssh" || addr.SourceRevision != server.Revision {
				continue
			}
			if !checked {
				if s.Background(ctx, tx, a, "services.read", contract.Scope(p.ID)) != nil {
					break
				}
				alternatives, err = s.maintenanceAlternatives(ctx, tx, a, servers, p, now)
				if err != nil {
					return nil, err
				}
				manage = s.Background(ctx, tx, a, "services.manage", contract.Scope(p.ID)) == nil
				checked = true
			}
			out = append(out, api.SSHMaintenanceMatch{ServerID: server.NodeID, Name: sanitize.Redact(p.Name), Address: sanitize.Redact(addr.Label),
				Target: api.ServiceRef{ID: p.ID, AddressID: addr.ID, Revision: p.Revision}, CanManage: manage, Alternatives: alternatives})
		}
	}
	return out, rows.Err()
}

// Only report a visible location's label and observation. Neither URLs nor
// identifiers of other hosts belong in the server maintenance response.
func (s *Service) maintenanceAlternatives(ctx context.Context, tx *sql.Tx, a access.Subject, servers map[string]api.SSHRef, p api.ServicePolicy, now int64) ([]api.SSHMaintenanceAlternative, error) {
	var out []api.SSHMaintenanceAlternative
	for _, addr := range p.Addresses {
		switch addr.Source {
		case "ssh":
			read := s.Optional["ssh"].Revision
			if _, selected := servers[addr.Target]; selected || read == nil {
				continue
			}
			revision, err := read(ctx, tx, a, addr.Target)
			if err != nil || revision != addr.SourceRevision {
				continue
			}
		case "http", "https":
			// An HTTP address can share the host being serviced. It is
			// evidence about another check, never proof of redundancy.
		default:
			continue
		}
		v := api.SSHMaintenanceAlternative{Source: addr.Source, Label: sanitize.Redact(addr.Label), Health: "unknown"}
		var raw []byte
		err := tx.QueryRowContext(ctx, `SELECT sample FROM service_observations
 WHERE space_id=? AND service_id=? AND target=? ORDER BY seq DESC LIMIT 1`, a.Space, p.ID, addr.ID).Scan(&raw)
		if err == nil {
			var o api.ServiceObservation
			if err := json.Unmarshal(raw, &o); err != nil {
				return nil, err
			}
			if o.Target == addr.ID && o.Source == addr.Source && o.At > 0 && o.At <= now {
				v.CheckedAt = o.At
				if p.Enabled && now-o.At <= (90*time.Second).Milliseconds() {
					v.Health, _ = health(1, []api.ServiceObservation{o})
				}
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}
