package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
)

// Freshness uses the same latest-per-property index as Latest. Do not read
// measurement values or let a backfill, obsolete type or old session replace
// a current observation. Any expired current property warrants attention.
func Freshness(ctx context.Context, tx *sql.Tx, space string, visible map[string]api.NodeDetail, generations map[string]int64, now int64) (map[string]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT r.node_id,r.type_id,r.capability,r.generation,r.fresh_until
 FROM telemetry_records r JOIN (
   SELECT max(seq) AS latest FROM telemetry_records
   WHERE space_id=? AND kind='property' AND disposition<>'history'
   GROUP BY node_id,type_id,capability,field
 ) p ON p.latest=r.seq WHERE r.disposition='current' AND r.quality='good'`, space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]string, len(visible))
	for id, n := range visible {
		if len(n.Schema.Properties) == 0 {
			result[id] = "none"
		} else {
			result[id] = "never"
		}
	}
	for rows.Next() {
		var id, typ string
		var version, generation, until int64
		if err := rows.Scan(&id, &typ, &version, &generation, &until); err != nil {
			return nil, err
		}
		n, ok := visible[id]
		if !ok || typ != n.TypeID || version != n.Version || result[id] == "none" {
			continue
		}
		switch {
		case generation != generations[id]:
			if result[id] == "never" {
				result[id] = "waiting"
			}
		case until <= now:
			result[id] = "stale"
		case result[id] != "stale":
			result[id] = "fresh"
		}
	}
	return result, rows.Err()
}
