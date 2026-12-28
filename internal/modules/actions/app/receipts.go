package app

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Receipts never uses lookup: opening a profile must not expire an operation
// or advance its dispatch. Report overdue work until its owner reconciles it.
func (s *Service) Receipts(ctx context.Context, in api.NodeRef) (api.ActionReceipts, error) {
	out := api.ActionReceipts{NodeID: in.ID, Items: []api.ActionReceipt{}}
	err := s.LocalRead(ctx, "actions.receipts", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.access(ctx, tx, a, in.ID, "actions.read"); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT a.id,a.member_id,a.plan,a.source,a.accepted_at,a.deadline,
 t.state,t.received_at,t.finished_at,t.late_at,t.confirmation='confirmed',t.finding<>''
 FROM action_targets t JOIN action_operations a ON a.space_id=t.space_id AND a.id=t.operation_id
 WHERE t.space_id=? AND t.node_id=? ORDER BY a.seq DESC LIMIT 3`, a.Space, in.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		now := s.Bus.Now().UnixMilli()
		for rows.Next() {
			var item api.ActionReceipt
			var member string
			var raw []byte
			var deadline, received, finished, late int64
			if err := rows.Scan(&item.ID, &member, &raw, &item.Source, &item.At, &deadline,
				&item.State, &received, &finished, &late, &item.Confirmed, &item.Checked); err != nil {
				return err
			}
			var plan contract.Plan
			if err := json.Unmarshal(raw, &plan); err != nil {
				return err
			}
			if plan.Actor.Space != a.Space || plan.Actor.Member != member || plan.View.Intent.NodeID != in.ID {
				return access.ErrDenied
			}
			item.Action = plan.View.Intent.Action
			if live(item.State) && deadline <= now {
				item.State = "overdue"
			}
			switch {
			case late != 0:
				item.At, item.Stage = late, "late"
			case finished != 0:
				item.At, item.Stage = finished, "finished"
			case received != 0:
				item.At, item.Stage = received, "received"
			default:
				item.Stage = "accepted"
			}
			out.Items = append(out.Items, item)
		}
		return rows.Err()
	})
	if err != nil {
		return api.ActionReceipts{}, err
	}
	return out, nil
}
