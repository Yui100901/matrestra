// Package access defines the in-process contract for authenticated commands.
// Feature modules retain ownership of policy facts and persistence.
package access

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/denial"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

var (
	ErrClosed    = errors.New("setup unavailable")
	ErrLastAdmin = errors.New("last administrator")
	ErrDenied    = denial.ErrDenied
	ErrConflict  = denial.ErrConflict
	ErrInvalid   = denial.ErrInvalid
	ErrSession   = errors.New("authentication required")
	ErrLimit     = errors.New("too many attempts")
)

type Subject struct {
	Space, Member, Principal, Person string
	MemberRevision                   int64
}

type Command func(context.Context, *sql.Tx, Subject) error

// Inspect returns the typed command and its current impact, never a digest
// supplied by the client. Confirmations are consumed in the effect transaction.
type Inspect func(context.Context, *sql.Tx, Subject) (any, error)

// Filter may only be used in the transaction which resolved the grants.
type Filter func(api.Scope) bool

type ObjectCheck struct {
	Point  string
	Target api.Scope
}

// GrantLookup is limited to one recorded member in one policy-stable
// transaction. It filters every target and time window separately.
type GrantLookup func(*sql.Tx, ...ObjectCheck) (string, error)

type Authority interface {
	// ObjectStamp checks an exact member kind and a set of ordinary object rights.
	// Empty checks establish membership only. It never creates a login or a Subject.
	ObjectStamp(ctx context.Context, tx *sql.Tx, space, member, kind string, checks ...ObjectCheck) (string, error)
	// WithGrantReads lets a policy-stable section reuse candidate reads only
	// in this transaction. It never grants access or reuses a decision.
	WithGrantReads(context.Context, *sql.Tx) context.Context
	GrantLookup(context.Context, *sql.Tx, Subject) (GrantLookup, error)
	// GrantStamp binds a recorded person to the live sources of specific grants.
	GrantStamp(context.Context, *sql.Tx, Subject, ...ObjectCheck) (string, error)
	StreamStamp(context.Context, *sql.Tx, ...ObjectCheck) (string, error)
	// Recheck evaluates a recorded actor without assuming their past grants still apply.
	Recheck(context.Context, *sql.Tx, Subject, string, string) (Filter, error)
	BackgroundSpace(context.Context, *sql.Tx, Subject, string) error
	// Background checks a queued command against the original member's current grants.
	Background(context.Context, *sql.Tx, Subject, string, api.Scope) error
	ScopeFilter(context.Context, *sql.Tx, string) (Filter, error)
	Run(ctx context.Context, action, permission string, do Command) error
	// LocalRead is only for stored views. Do not use its result as authority
	// to start a stream, dispatch a job, or call an external service.
	LocalRead(ctx context.Context, action, permission string, do Command) error
	AffectedBindings(context.Context, *sql.Tx, string, string, []api.Scope) ([]string, error)
	Holders(ctx context.Context, tx *sql.Tx, point string) ([]api.Recipient, error)
	Check(ctx context.Context, tx *sql.Tx, point string) error
	Demand(ctx context.Context, tx *sql.Tx, point string, target api.Scope) error
	// Acknowledge is for a service-selected impact review. It cannot issue
	// an identity proof. Recompute the same command in the effect transaction.
	Acknowledge(ctx context.Context, action, permission string, inspect Inspect) (api.Ticket, error)
	ConsumeImpact(ctx context.Context, tx *sql.Tx, token, action string, command any) error
	Confirm(ctx context.Context, proof api.Proof, action, permission string, inspect Inspect) (api.Ticket, error)
	Consume(ctx context.Context, tx *sql.Tx, token, action string, command any) error
}

type Runtime struct {
	Bus *work.Bus
	Authority
}

func (a Subject) Trace(target string) work.Trace {
	return work.Trace{Space: a.Space, Actor: a.Principal, Subject: a.Member, Target: target, Cause: rand.Text()}
}

func (r Runtime) Audit(ctx context.Context, tx *sql.Tx, a Subject, action, target string) error {
	return r.Bus.Audit(ctx, tx, a.Trace(target), action, "ok")
}
