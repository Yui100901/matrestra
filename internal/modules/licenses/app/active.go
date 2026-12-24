package app

import (
	"context"
	"database/sql"
	identity "github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/modules/licenses/contract"
)

// Candidates returns references only. Call Grant on every selected lease
// before admission. Reading this list never acquires or extends a seat.
func (s *Service) Candidates(ctx context.Context, tx *sql.Tx, d identity.Subject) ([]contract.Claim, error) {
	if err := s.Bus.Require(ctx, tx, "licenses"); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT installation_id,release_id,binding_id,binding_generation
 FROM license_leases WHERE space_id=? AND device_id=? AND key_version=? AND session_generation=? AND expires_at>? ORDER BY binding_id`,
		d.Space, d.DeviceID, d.KeyVersion, d.Generation, s.Bus.Now().UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []contract.Claim
	for rows.Next() {
		var c contract.Claim
		if err := rows.Scan(&c.InstallationID, &c.ReleaseID, &c.BindingID, &c.BindingGeneration); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
