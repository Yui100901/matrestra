package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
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

// A single APP submission resolves the requested operation during Exposure.
// Admission and the synchronous engine callback both need that same binding.
// This short-lived context contains no credential or caller authorization.
// Every caller, graph, input, deadline and session still has its own guard.
// Neither recovery nor physical delivery can reuse the writer transaction.
type selectionKey struct{}
type selection struct {
	tx       *sql.Tx
	ref      api.OperationRef
	space    string
	resolved bound
}

func (s *Service) AppPreflight(ctx context.Context, tx *sql.Tx, ref api.OperationRef) context.Context {
	return context.WithValue(ctx, selectionKey{}, &selection{tx: tx, ref: ref})
}

func selected(ctx context.Context, tx *sql.Tx, ref api.OperationRef) *selection {
	v, ok := ctx.Value(selectionKey{}).(*selection)
	if !ok || tx == nil || v.tx != tx || v.ref != ref {
		return nil
	}
	return v
}
