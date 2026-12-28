package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/services/domain"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func currentIncident(ctx context.Context, tx *sql.Tx, space, service, id string) (api.ServiceIncident, error) {
	var raw []byte
	var current api.ServiceIncident
	err := tx.QueryRowContext(ctx, "SELECT incident FROM service_incidents WHERE space_id=? AND service_id=? AND target=? AND closed_at=0", space, service, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return current, nil
	}
	if err != nil {
		return current, err
	}
	err = json.Unmarshal(raw, &current)
	return current, err
}

// Use the same transition for policy previews and durable events. An edit
// can close an incident or release a notification even in manual mode.
func nextIncident(p api.ServicePolicy, current api.ServiceIncident, sample *api.ServiceObservation, now int64, removed bool) (api.ServiceIncident, string, bool) {
	next, event := domain.Advance(p, current, sample, now)
	if removed && next.Count != 0 {
		next.ClosedAt, next.State, event = now, "retired", "retired"
	}
	notify := !domain.Muted(p, now) && (event == "open" && !next.Notified || (event == "recovered" || event == "retired") && next.Notified)
	return next, event, notify
}

func (s *Service) advance(ctx context.Context, tx *sql.Tx, space string, p api.ServicePolicy, id string, sample *api.ServiceObservation, now int64, removed bool) error {
	// A server window applies only to the approved SSH address and policy
	// revision. Do not modify the service-wide maintenance window.
	if !removed && s.ServerMuted != nil && !domain.Muted(p, now) {
		for _, addr := range p.Addresses {
			if addr.ID == id && addr.Source == "ssh" && s.ServerMuted(ctx, tx, space, api.ServiceRef{ID: p.ID, Revision: p.Revision, AddressID: id}, addr, now) {
				p.WindowStart, p.WindowEnd = now, now+1
				break
			}
		}
	}
	current, err := currentIncident(ctx, tx, space, p.ID, id)
	if err != nil {
		return err
	}
	next, event, notify := nextIncident(p, current, sample, now, removed)
	if next == current || next.Count == 0 {
		return nil
	}
	if next.ID == "" {
		next.ID = rand.Text()
	}
	if event != "" {
		e := api.ServiceEvent{IncidentID: next.ID, Target: id, At: now, Kind: event, Cause: next.Cause, Muted: domain.Muted(p, now)}
		if notify && s.Notify != nil {
			if err = s.Notify(ctx, tx, space, p.ID, e); err != nil && !errors.Is(err, work.ErrUnavailable) {
				return err
			}
			next.Notified = err == nil
		}
		data, err := json.Marshal(e)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO service_events(space_id,service_id,event) VALUES(?,?,?)", space, p.ID, data); err != nil {
			return err
		}
	}
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO service_incidents(space_id,service_id,target,id,closed_at,incident) VALUES(?,?,?,?,?,?)
 ON CONFLICT(space_id,id) DO UPDATE SET closed_at=excluded.closed_at,incident=excluded.incident`, space, p.ID, id, next.ID, next.ClosedAt, data)
	return err
}

func (s *Service) record(ctx context.Context, tx *sql.Tx, space string, p api.ServicePolicy, items []api.ServiceObservation) error {
	now := s.Bus.Now().UnixMilli()
	for _, o := range items {
		data, err := json.Marshal(o)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO service_observations(space_id,service_id,target,at,sample) VALUES(?,?,?,?,?)`, space, p.ID, o.Target, o.At, data); err != nil {
			return err
		}
		if err = s.advance(ctx, tx, space, p, o.Target, &o, now, false); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM service_observations WHERE space_id=? AND service_id=? AND seq<
 (SELECT seq FROM service_observations WHERE space_id=? AND service_id=? ORDER BY seq DESC LIMIT 1 OFFSET 959)`, space, p.ID, space, p.ID)
	return err
}
