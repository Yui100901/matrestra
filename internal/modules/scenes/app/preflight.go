package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/internal/platform/access"
)

// A preflight reads policy, never edits it. IAM can reuse the same grant
// candidates per recorded actor while still checking every time and scope.
// The copy and all its lookups die with this single transaction.
type preflight struct {
	access.Authority
	tx     *sql.Tx
	actors map[access.Subject]access.GrantLookup
}

func (s *Service) checking(tx *sql.Tx) *Service {
	local := *s
	local.Authority = &preflight{Authority: s.Authority, tx: tx, actors: map[access.Subject]access.GrantLookup{}}
	return &local
}

func (p *preflight) GrantStamp(ctx context.Context, tx *sql.Tx, a access.Subject, checks ...access.ObjectCheck) (string, error) {
	if p.tx != tx || tx == nil {
		return "", access.ErrDenied
	}
	lookup := p.actors[a]
	if lookup == nil {
		var err error
		lookup, err = p.GrantLookup(ctx, tx, a)
		if err != nil {
			return "", err
		}
		p.actors[a] = lookup
	}
	return lookup(tx, checks...)
}
