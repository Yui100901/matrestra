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

func (s *Service) advance(ctx context.Context, tx *sql.Tx, space string, p api.ServicePolicy, id string, sample *api.ServiceObservation, now int64, removed bool) error {
	var raw []byte
	var current api.ServiceIncident
	err := tx.QueryRowContext(ctx, "SELECT incident FROM service_incidents WHERE space_id=? AND service_id=? AND target=? AND closed_at=0", space, p.ID, id).Scan(&raw)
	if err == nil {
		if err = json.Unmarshal(raw, &current); err != nil {
			return err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	next, event := domain.Advance(p, current, sample, now)
	if next == current && !removed {
		return nil
	}
	if next.Count == 0 {
		return nil
	}
	if removed {
		next.ClosedAt, next.State, event = now, "retired", "retired"
	}
	if next.ID == "" {
		next.ID = rand.Text()
	}
	if event != "" {
		e := api.ServiceEvent{IncidentID: next.ID, Target: id, At: now, Kind: event, Cause: next.Cause, Muted: domain.Muted(p, now)}
		notify := !e.Muted && (event == "open" && !next.Notified || (event == "recovered" || event == "retired") && next.Notified)
		if notify {
			if s.Notify != nil {
				if err = s.Notify(ctx, tx, space, p.ID, e); err != nil && !errors.Is(err, work.ErrUnavailable) {
					return err
				}
				next.Notified = err == nil
			}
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
