package app

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	logs "github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Store the effect outcome in the same fenced transaction as the step.
// Output values can contain business data and stay in the run view.
func (s *Service) recordOutput(ctx context.Context, tx *sql.Tx, x execution, step api.RunStep) error {
	message := fmt.Sprintf("%s #%d %s outputs=%d", step.Node, step.Iteration, step.Status, len(step.Outputs))
	_, err := tx.ExecContext(ctx, "INSERT INTO engine_output(space_id,run_id,at,message) VALUES(?,?,?,?)", x.ActorRecord.Space, x.ID, s.Bus.Now().UnixMilli(), message)
	return err
}
func LogResource(ctx context.Context, tx *sql.Tx, space string, v api.LogSource) (access.ObjectCheck, error) {
	var graph string
	err := tx.QueryRowContext(ctx, "SELECT graph_id FROM engine_runs WHERE space_id=? AND id=?", space, v.Target).Scan(&graph)
	return access.ObjectCheck{Point: "engine.read", Target: contract.Scope(graph)}, err
}
func Output(ctx context.Context, tx *sql.Tx, space, id string, cur logs.Cursor) (logs.Batch, error) {
	b := logs.Batch{Next: cur}
	rows, err := tx.QueryContext(ctx, "SELECT seq,at,message FROM engine_output WHERE space_id=? AND run_id=? AND seq>? ORDER BY seq LIMIT 129", space, id, cur.Offset)
	if err != nil {
		return b, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(b.Lines) == 128 {
			b.More = true
			break
		}
		var v logs.Entry
		if err := rows.Scan(&b.Next.Offset, &v.At, &v.Text); err != nil {
			return b, err
		}
		b.Lines = append(b.Lines, v)
	}
	return b, rows.Err()
}
