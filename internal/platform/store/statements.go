package store

import (
	"context"
	"database/sql"
	"sync"
)

type statementsKey struct{}

type statements struct {
	tx      *sql.Tx
	mu      sync.Mutex
	byQuery map[string]*sql.Stmt
}

// WithStatements lets a bounded loop reuse the preparation of its static
// SQL. The transaction owns and closes the statements on commit or rollback.
// Each call still executes the query with its own current arguments.
func WithStatements(ctx context.Context, tx *sql.Tx) context.Context {
	if current, _ := ctx.Value(statementsKey{}).(*statements); current != nil && current.tx == tx {
		return ctx
	}
	return context.WithValue(ctx, statementsKey{}, &statements{tx: tx, byQuery: make(map[string]*sql.Stmt)})
}

type repeated struct{ tx *sql.Tx }

// Repeated identifies statements that recur on the same transaction.
// Outside a matching WithStatements scope it uses the original Tx directly.
func Repeated(tx *sql.Tx) repeated { return repeated{tx} }

func (r repeated) statement(ctx context.Context, query string) (*sql.Stmt, error) {
	s, _ := ctx.Value(statementsKey{}).(*statements)
	if s == nil || s.tx != r.tx {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if stmt := s.byQuery[query]; stmt != nil {
		return stmt, nil
	}
	stmt, err := r.tx.PrepareContext(ctx, query)
	if err != nil {
		return nil, err
	}
	s.byQuery[query] = stmt
	return stmt, nil
}

func (r repeated) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	stmt, err := r.statement(ctx, query)
	if err != nil {
		return nil, err
	}
	if stmt == nil {
		return r.tx.ExecContext(ctx, query, args...)
	}
	return stmt.ExecContext(ctx, args...)
}

type prepareError struct{ err error }

func (e prepareError) Scan(...any) error { return e.err }

func (r repeated) QueryRowContext(ctx context.Context, query string, args ...any) interface{ Scan(...any) error } {
	stmt, err := r.statement(ctx, query)
	if err != nil {
		return prepareError{err}
	}
	if stmt == nil {
		return r.tx.QueryRowContext(ctx, query, args...)
	}
	return stmt.QueryRowContext(ctx, args...)
}
