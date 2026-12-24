package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Impact refuses an incomplete lifecycle preview. A service that the
// operator cannot see must be reviewed by an authorized operator.
func (s *Service) Impact(ctx context.Context, tx *sql.Tx, a access.Subject, node string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT policy FROM service_records WHERE space_id=? ORDER BY id", a.Space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var raw []byte
		var policy api.ServicePolicy
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &policy); err != nil {
			return nil, err
		}
		if slices.ContainsFunc(policy.Addresses, func(v api.ServiceAddress) bool { return v.Source == "ssh" && v.Target == node }) {
			if err = s.Background(ctx, tx, a, "services.read", contract.Scope(policy.ID)); err != nil {
				return nil, err
			}
			out = append(out, policy.Name+" · "+policy.ID)
		}
	}
	return out, rows.Err()
}
