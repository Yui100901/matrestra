package app

import (
	"context"
	"database/sql"
	"slices"

	"github.com/Yui100901/matrestra/api"
	identity "github.com/Yui100901/matrestra/internal/modules/identity/contract"
)

// Occupancy is an online, current-session assertion. An unexpired lease from
// a detached connection, former device generation or old key does not count.
func online(d identity.Record, now int64) bool {
	return d.State == "active" && d.SessionID != "" && d.IdleUntil > now
}
func currentSeat(d identity.Record, session, version, now int64) bool {
	return online(d, now) && d.Generation == session && d.KeyVersion == version
}

// usage reads only authorized rows. Bindings without a live lease collapse
// into one count per license. Resolve each remaining device once in this same
// transaction, without projecting identity or installation data into the list.
func (s *Service) usage(ctx context.Context, tx *sql.Tx, space string, items []api.License, now int64, nodes map[string]struct{}) error {
	devices := make(map[string]identity.Record)
	for batch := range slices.Chunk(items, 16) {
		args := make([]any, 19)
		args[0], args[1], args[2] = now, now, space
		byID := make(map[string]*api.License, len(batch))
		for i := range batch {
			args[i+3] = batch[i].ID
			byID[batch[i].ID] = &batch[i]
		}
		rows, err := tx.QueryContext(ctx, `SELECT b.license_id,coalesce(l.device_id,''),coalesce(l.session_generation,0),coalesce(l.key_version,0),count(*)
 FROM license_bindings b LEFT JOIN license_leases l
 ON l.space_id=b.space_id AND l.license_id=b.license_id AND l.binding_id=b.id AND l.device_id=b.device_id
 AND l.refreshed_at<=? AND l.expires_at>?
 WHERE b.space_id=? AND b.ended_at=0 AND b.license_id IN (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
 GROUP BY b.license_id,l.device_id,l.session_generation,l.key_version`, args...)
		if err != nil {
			return err
		}
		type entry struct {
			id, device       string
			session, version int64
			count            int
		}
		var candidates []entry
		for rows.Next() {
			var row entry
			if err := rows.Scan(&row.id, &row.device, &row.session, &row.version, &row.count); err != nil {
				rows.Close()
				return err
			}
			byID[row.id].Bound += row.count
			if row.device != "" {
				candidates = append(candidates, row)
			}
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, row := range candidates {
			d, ok := devices[row.device]
			if !ok {
				d, err = s.Device(ctx, tx, space, row.device)
				if err != nil {
					return err
				}
				devices[row.device] = d
			}
			if currentSeat(d, row.session, row.version, now) {
				byID[row.id].Occupied += row.count
				if nodes != nil && d.NodeID != "" {
					nodes[d.NodeID] = struct{}{}
				}
			}
		}
	}
	return nil
}
