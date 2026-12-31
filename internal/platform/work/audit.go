// Package work coordinates transactional effects in the embedded host.
// Commands and consumers may only perform local, bounded database work.
package work

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"regexp"
	"sync/atomic"
	"time"

	"github.com/Yui100901/matrestra/internal/platform/store"
	"github.com/Yui100901/matrestra/internal/platform/store/dbgen"
)

var (
	ErrFrozen      = errors.New("scheduling frozen")
	ErrFull        = errors.New("work queue full")
	ErrDuplicate   = errors.New("message already submitted")
	ErrInvalid     = errors.New("invalid work metadata")
	ErrUnavailable = errors.New("module unavailable")
)

type Command func(context.Context, *sql.Tx) error

// Trace contains stable identifiers only. Never put user input, error strings,
// request bodies or credentials in these fields.
type Trace struct {
	Space, Actor, Subject, Target, Cause string
}
type Record struct {
	Trace
	Action, Outcome string
	At              int64
}

// DeviceTraffic counts completed exchanges at the shared application boundary.
// It is scoped to one host, with no per-user or per-device labels.
type DeviceTraffic struct {
	Active, Accepted, Rejected, Unavailable, Failed atomic.Int64
}

type Bus struct {
	Devices            DeviceTraffic
	DB                 *store.DB
	Now                func() time.Time
	Limit, MaxAttempts int
	// Gate rechecks module availability inside the same writer transaction.
	Gate func(context.Context, *sql.Tx, string) error
	// BeforeResume invalidates module credentials in the unfreeze transaction.
	BeforeResume Command
}

func New(db *store.DB) *Bus { return &Bus{DB: db, Now: time.Now, Limit: 1024, MaxAttempts: 4} }

var identifier = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,128}$`)

func valid(values ...string) bool {
	for _, v := range values {
		if !identifier.MatchString(v) {
			return false
		}
	}
	return true
}

func (b *Bus) running(ctx context.Context, tx *sql.Tx) error {
	row, err := dbgen.New(tx).Instance(ctx)
	if err != nil {
		return err
	}
	if row.Frozen != 0 {
		return ErrFrozen
	}
	return nil
}

func (b *Bus) gate(ctx context.Context, tx *sql.Tx, module string) error {
	if b.Gate != nil {
		return b.Gate(ctx, tx, module)
	}
	return nil
}

// Require is the in-transaction admission check for requests which have
// no human session (devices, internal dispatchers and timed work).
func (b *Bus) Require(ctx context.Context, tx *sql.Tx, id string) error {
	if b.Gate == nil {
		return ErrUnavailable
	}
	if err := b.running(ctx, tx); err != nil {
		return err
	}
	return b.Gate(ctx, tx, id)
}

func (b *Bus) Audit(ctx context.Context, tx *sql.Tx, t Trace, action, outcome string) error {
	if !valid(t.Space, t.Actor, t.Subject, t.Target, t.Cause, action) {
		return ErrInvalid
	}
	_, err := store.Repeated(tx).ExecContext(ctx, `INSERT INTO audit_records(id,space_id,actor,subject,target,cause,action,outcome,at)
 VALUES(?,?,?,?,?,?,?,?,?)`, rand.Text(), t.Space, t.Actor, t.Subject, t.Target, t.Cause, action, outcome, b.Now().UnixMilli())
	return err
}

// History is internal. Callers must authorize the exact space and redact the
// returned identifiers for presentation. A cause ID alone is not authority.
func (b *Bus) History(ctx context.Context, space, cause string) ([]Record, error) {
	rows, err := b.DB.Read().QueryContext(ctx, `SELECT actor,subject,target,action,outcome,at
 FROM audit_records WHERE space_id=? AND cause=? ORDER BY seq`, space, cause)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []Record
	for rows.Next() {
		r := Record{Trace: Trace{Space: space, Cause: cause}}
		if err := rows.Scan(&r.Actor, &r.Subject, &r.Target, &r.Action, &r.Outcome, &r.At); err != nil {
			return nil, err
		}
		records = append(records, r)
	}
	return records, rows.Err()
}

func (b *Bus) Change(ctx context.Context, t Trace, action string, apply Command, events ...Event) error {
	return b.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if err := b.running(ctx, tx); err != nil {
			return err
		}
		if err := b.RequireSpace(ctx, tx, t.Space); err != nil {
			return err
		}
		if err := apply(ctx, tx); err != nil {
			return err
		}
		if err := b.Audit(ctx, tx, t, action, "ok"); err != nil {
			return err
		}
		for _, event := range events {
			if err := b.Publish(ctx, tx, t, event); err != nil {
				return err
			}
		}
		return nil
	})
}
