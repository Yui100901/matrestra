package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

// Record exposes only transaction-local identity facts to module adapters.
// Neither the node address nor the identity hint comes from a client.
func Record(ctx context.Context, tx *sql.Tx, space, id string) (contract.Record, error) {
	var v contract.Record
	err := store.Repeated(tx).QueryRowContext(ctx, `SELECT d.space_id,d.id,d.node_id,d.type_id,d.key_version,d.generation,d.revision,d.state,k.capability,c.expires_at,coalesce(s.id,''),CASE WHEN s.detached_at=0 THEN s.idle_until ELSE 0 END,coalesce(s.channel,''),coalesce(s.agent_diagnostics,0)
 FROM device_identities d JOIN device_keys k ON k.device_id=d.id AND k.version=d.key_version
 JOIN device_codes c ON c.device_id=d.id AND c.key_version=d.key_version
 LEFT JOIN device_sessions s ON s.device_id=d.id AND s.key_version=d.key_version AND s.generation=d.generation AND s.ended_at IS NULL
 WHERE d.space_id=? AND d.id=?`, space, id).Scan(&v.Space, &v.DeviceID, &v.NodeID, &v.TypeID, &v.KeyVersion, &v.Generation, &v.Revision, &v.State, &v.Capability, &v.InviteUntil, &v.SessionID, &v.IdleUntil, &v.Channel, &v.AgentDiagnostics)
	if errors.Is(err, sql.ErrNoRows) {
		return contract.Record{}, access.ErrDenied
	}
	return v, err
}
