package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/Yui100901/matrestra/api"
	logs "github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func LogResource(ctx context.Context, tx *sql.Tx, space string, v api.LogSource) (access.ObjectCheck, error) {
	var id string
	err := tx.QueryRowContext(ctx, "SELECT id FROM service_records WHERE space_id=? AND id=?", space, v.Target).Scan(&id)
	return access.ObjectCheck{Point: "services.read", Target: contract.Scope(id)}, err
}

// Output only projects monitoring facts. No address, body or external
// error string crosses the module boundary.
func Output(ctx context.Context, tx *sql.Tx, space, id string, cur logs.Cursor) (logs.Batch, error) {
	b := logs.Batch{Next: cur}
	rows, err := tx.QueryContext(ctx, "SELECT seq,sample FROM service_observations WHERE space_id=? AND service_id=? AND seq>? ORDER BY seq LIMIT 129", space, id, cur.Offset)
	if err != nil {
		return b, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(b.Lines) == 128 {
			b.More = true
			break
		}
		var raw []byte
		if err := rows.Scan(&b.Next.Offset, &raw); err != nil {
			return b, err
		}
		var o api.ServiceObservation
		if err = json.Unmarshal(raw, &o); err != nil {
			return b, err
		}
		b.Lines = append(b.Lines, logs.Entry{At: o.At, Text: fmt.Sprintf("%s %s %s status=%d %d%s %s %s", o.Source, o.Target, o.Quality, o.Status, o.Value, o.Unit, o.Stage, o.Cause)})
	}
	return b, rows.Err()
}
