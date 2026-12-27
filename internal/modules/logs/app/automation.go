package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// SignalSource reauthorizes the fixed source, its collector and the graph's
// recorded actor without relying on an interactive log subscription.
func (s *Service) SignalSource(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.LogRef, collector bool) (Collection, error) {
	c, err := s.live(ctx, tx, a.Space, ref.ID)
	if err != nil {
		return Collection{}, err
	}
	if c.Source.Kind != "device" || c.Source.Revision != ref.Revision || collector && !c.Source.NotifyCollector {
		return Collection{}, access.ErrDenied
	}
	if err = s.collectible(ctx, tx, c); err != nil {
		return Collection{}, err
	}
	resources, err := s.Providers[c.Source.Kind].checks(ctx, tx, a.Space, c.Source)
	if err != nil {
		return Collection{}, err
	}
	scope := contract.Scope(c.Source)
	checks := append([]access.ObjectCheck{{Point: "logs.read", Target: scope}, {Point: "logs.filter", Target: scope}}, resources...)
	if _, err = s.GrantStamp(ctx, tx, a, checks...); err != nil {
		return Collection{}, err
	}
	if collector {
		if _, err = s.GrantStamp(ctx, tx, c.Actor, checks...); err != nil {
			return Collection{}, err
		}
	}
	return c, nil
}
