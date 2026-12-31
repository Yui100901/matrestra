package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/hostpolicy"
)

// ProtectAgent applies deployment protection even to an operator without
// permission to inspect SSH credentials. A server with no SSH endpoint may
// use its outbound agent. Never expose connection details to that agent.
func (s *Service) ProtectAgent(ctx context.Context, tx *sql.Tx, space, node string) (int64, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT binding FROM ssh_bindings WHERE space_id=? AND node_id=?", space, node).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var b api.SSHBinding
	if err = json.Unmarshal(raw, &b); err != nil {
		return 0, err
	}
	if b.NodeID != node {
		return 0, access.ErrDenied
	}
	for _, pin := range []string{b.Trusted.Fingerprint, b.Observed.Fingerprint} {
		if pin != "" {
			if err = hostpolicy.CheckOperation(ctx, tx, s.Protected, pin, "command"); err != nil {
				return 0, err
			}
		}
	}
	return b.Revision, nil
}
