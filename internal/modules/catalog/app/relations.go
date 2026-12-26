package app

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// Run only for a single authorized live entry. Each installed owner checks
// its own scope in the same transaction. Never expose a count of hidden links.
func (s *Service) destinations(ctx context.Context, tx *sql.Tx, a access.Subject, out *api.CatalogPage) error {
	r := out.Items[0]
	if r.Owner == "nodes" || r.Owner == "services" {
		allow, err := s.ScopeFilter(ctx, tx, r.Owner+".read")
		if err != nil && !errors.Is(err, access.ErrDenied) {
			return err
		}
		out.OpenOwner = err == nil && allow(r.Scope)
	}
	for _, owner := range slices.Sorted(maps.Keys(s.Related)) {
		if err := s.Bus.Require(ctx, tx, owner); errors.Is(err, work.ErrUnavailable) {
			continue
		} else if err != nil {
			return err
		}
		related, err := s.Related[owner](ctx, tx, a, r)
		if errors.Is(err, access.ErrDenied) || errors.Is(err, work.ErrUnavailable) {
			continue
		}
		if err != nil {
			return err
		}
		out.Related = append(out.Related, related...)
	}
	return nil
}
