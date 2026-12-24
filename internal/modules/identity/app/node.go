package app

import (
	"context"
	"database/sql"
	"errors"
	"github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// ByNode follows the authoritative space/node relationship, never an address
// or installation supplied by an operator.
func ByNode(ctx context.Context, tx *sql.Tx, space, node string) (contract.Record, error) {
	var id string
	err := tx.QueryRowContext(ctx, "SELECT id FROM device_identities WHERE space_id=? AND node_id=?", space, node).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return contract.Record{}, access.ErrDenied
	}
	if err != nil {
		return contract.Record{}, err
	}
	return Record(ctx, tx, space, id)
}
