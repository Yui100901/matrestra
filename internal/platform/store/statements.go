package store

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"
)

type statementsKey struct{}

type statements struct {
	plans   *writerPlans
	missing []string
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
	if s.plans != nil {
		if plan, ok := s.plans.items.Load(query); ok {
			stmt := r.tx.StmtContext(ctx, plan.(*sql.Stmt))
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			s.byQuery[query] = stmt
			return stmt, nil
		}
	}
	stmt, err := r.tx.PrepareContext(ctx, query)
	if err != nil {
		return nil, err
	}
	s.byQuery[query] = stmt
	if s.plans != nil && len(s.missing) < maxWriterPlans {
		s.missing = append(s.missing, query)
	}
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

// A plan belongs to one writer pool. Bind it back to each current Tx with
// StmtContext, never execute it on the pool or carry results across requests.
const maxWriterPlans = 32

type writerPlans struct {
	mu     sync.Mutex
	items  sync.Map // static SQL -> *sql.Stmt
	count  int
	closed bool
}

// WriteRepeated has the same commit and cancellation semantics as Write.
// Opt in only on hot paths that mark constant SQL with Repeated. Collect
// cold templates locally so a rollback cannot populate the next request.
func (db *DB) WriteRepeated(ctx context.Context, fn func(context.Context, *sql.Tx) error) error {
	var pending []string
	err := db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		s := &statements{tx: tx, plans: &db.plans, byQuery: make(map[string]*sql.Stmt)}
		if err := fn(context.WithValue(ctx, statementsKey{}, s), tx); err != nil {
			return err
		}
		s.mu.Lock()
		pending = s.missing
		s.mu.Unlock()
		return nil
	})
	if err == nil && len(pending) > 0 {
		db.plans.prepare(ctx, db.writer, pending)
	}
	return err
}

// The transaction must release the sole writer before PrepareContext.
// Warming is optional. Never retry the operation or replace its committed
// result when another request owns the writer or a schema has changed.
func (p *writerPlans) prepare(ctx context.Context, db *sql.DB, queries []string) {
	if !p.mu.TryLock() {
		return
	}
	defer p.mu.Unlock()
	if p.closed || p.count == maxWriterPlans {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Millisecond)
	defer cancel()
	for _, q := range queries {
		if _, ok := p.items.Load(q); ok {
			continue
		}
		stmt, err := db.PrepareContext(ctx, q)
		if err != nil {
			return
		}
		p.items.Store(q, stmt)
		p.count++
		if p.count == maxWriterPlans {
			return
		}
	}
}

func (p *writerPlans) close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	var err error
	p.items.Range(func(_, v any) bool {
		err = errors.Join(err, v.(*sql.Stmt).Close())
		return true
	})
	p.items.Clear()
	p.count = 0
	return err
}
