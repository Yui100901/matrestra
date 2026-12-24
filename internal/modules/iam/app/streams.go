package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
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
	// Unrelated membership edits change the space revision. A peer losing
	// access must not interrupt a still-authorized reader.
	mac := hmac.New(sha256.New, s.impactKey)
	err = json.NewEncoder(mac).Encode([]any{"streams-v1", a.session, a.epoch, a.subject(), scope})
	return string(mac.Sum(nil)), err
}
