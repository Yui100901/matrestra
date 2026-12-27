package events

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"

	"github.com/Yui100901/matrestra/internal/platform/module"
)

// Match stop's enabled predicates across all spaces. The policy revision
// changes on reconfiguration; observations and delivery cursors do not
// change the set of configurations that need an explicit restart.
func inspectStop(ctx context.Context, tx *sql.Tx, space string) (module.DisableImpact, error) {
	out := module.DisableImpact{Counts: []module.ConfigurationCount{
		{Code: "event_windows", Require: []string{"events.manage", "telemetry.read"}},
		{Code: "event_subscriptions", Require: []string{"events.manage", "telemetry.read", "telemetry.events"}},
	}}
	hash := sha256.New()
	encoder := json.NewEncoder(hash)
	for i, query := range []string{
		`SELECT space_id,'',node_id,field,revision FROM event_windows WHERE enabled=1 ORDER BY space_id,node_id,field`,
		`SELECT space_id,member_id,node_id,field,revision FROM event_subscriptions WHERE enabled=1 ORDER BY space_id,member_id,node_id,field`,
	} {
		rows, err := tx.QueryContext(ctx, query)
		if err != nil {
			return module.DisableImpact{}, err
		}
		defer rows.Close()
		for rows.Next() {
			var tenant, member, node, field string
			var revision int64
			if err := rows.Scan(&tenant, &member, &node, &field, &revision); err != nil {
				return module.DisableImpact{}, err
			}
			if err := encoder.Encode([]any{out.Counts[i].Code, tenant, member, node, field, revision}); err != nil {
				return module.DisableImpact{}, err
			}
			if tenant == space {
				out.Counts[i].Count++
			}
		}
		if err := rows.Err(); err != nil {
			return module.DisableImpact{}, err
		}
	}
	out.Fingerprint = hex.EncodeToString(hash.Sum(nil))
	return out, nil
}
