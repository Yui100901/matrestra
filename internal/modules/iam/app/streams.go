package app

import (
	"context"
	"database/sql"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// StreamStamp binds an ephemeral cursor to the current login, module
// generations and effective object grants. Call again before every delivery.
func (s *Service) StreamStamp(ctx context.Context, tx *sql.Tx, checks ...access.ObjectCheck) (string, error) {
	a, err := s.current(ctx, tx)
	if err != nil {
		return "", err
	}
	if a.mustChange || len(checks) == 0 {
		return "", ErrDenied
	}
	type authorization struct {
		Check      access.ObjectCheck
		Generation int64
		Grants     []api.Source
	}
	var scope []authorization
	for _, check := range checks {
		if !domain.Valid(check.Target, false) {
			return "", ErrDenied
		}
		grants, err := s.grantsForObject(ctx, tx, a, check.Point)
		if err != nil {
			return "", err
		}
		module, _, _ := strings.Cut(check.Point, ".")
		rev, err := s.bus.Generation(ctx, tx, module)
		if err != nil {
			return "", ErrDenied
		}
		v := authorization{Check: check, Generation: rev}
		for _, g := range grants {
			if domain.Covers(g.Scope, check.Target) {
				v.Grants = append(v.Grants, g)
			}
		}
		if len(v.Grants) == 0 {
			return "", ErrDenied
		}
		scope = append(scope, v)
	}
	mac, err := s.commandMAC(a, "streams.read", scope)
	return string(mac), err
}
