package work

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/internal/platform"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

var trace = Trace{"east", "operator", "person", "item", "request"}
var event = Event{"event_1", "count", "platform", "changed"}

func fresh(t *testing.T) (*Bus, func() *Bus) {
	t.Helper()
	k := make([]byte, 32)
	rand.Read(k)
	dir := filepath.Join(t.TempDir(), "db")
	def, err := module.Parse(platform.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000000, 0)
	open := func() *Bus {
		db, err := store.Open(t.Context(), dir, k)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		if err := db.Migrate(t.Context(), []store.Schema{{Definition: def, Files: platform.Migrations}}); err != nil {
			t.Fatal(err)
		}
		b := New(db)
		b.Now = func() time.Time { return now }
		return b
	}
	bus := open()
	if err := bus.DB.Write(t.Context(), exec("CREATE TABLE effects(v TEXT)")); err != nil {
		t.Fatal(err)
	}
	return bus, open
}

func exec(q string) Command {
	return func(ctx context.Context, tx *sql.Tx) error { _, err := tx.ExecContext(ctx, q); return err }
}

func count(t *testing.T, b *Bus, table string, want int) {
	t.Helper()
	var got int
	if err := b.DB.Read().QueryRow("SELECT count(*) FROM " + table).Scan(&got); err != nil || got != want {
		t.Fatalf("%s=%d want %d: %v", table, got, want, err)
	}
}

func TestAtomicChange(t *testing.T) {
	b, _ := fresh(t)
	ctx := t.Context()
	for _, fn := range []Command{
		exec("INSERT INTO missing VALUES(1)"),
		exec("INSERT INTO effects VALUES('x'); CREATE TRIGGER break_audit BEFORE INSERT ON audit_records BEGIN SELECT RAISE(ABORT,'injected'); END;"),
	} {
		if err := b.Change(ctx, trace, "update", fn, event); err == nil {
			t.Fatal("expected failure")
		}
		for _, table := range []string{"effects", "audit_records", "outbox"} {
			count(t, b, table, 0)
		}
	}
	if err := b.Change(ctx, trace, "user password!", exec("INSERT INTO effects VALUES('x')")); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	b.Limit = 0
	if err := b.Change(ctx, trace, "update", exec("INSERT INTO effects VALUES('x')"), event); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
	count(t, b, "effects", 0)
}

func TestCrashBeforeDelivery(t *testing.T) {
	b, open := fresh(t)
	ctx := t.Context()
	e2 := event
	e2.Consumer = "second"
	change := func() error {
		return b.Change(ctx, trace, "update", exec("INSERT INTO effects VALUES('command')"), event, e2)
	}
	if err := change(); err != nil {
		t.Fatal(err)
	}
	if err := b.DB.Close(); err != nil {
		t.Fatal(err)
	}
	b = open()
	if err := change(); !errors.Is(err, ErrDuplicate) {
		t.Fatal(err)
	}
	for _, consumer := range []string{"count", "second"} {
		for i := 0; i < 2; i++ {
			if i == 1 {
				// Simulate an acknowledgement being replayed despite an inbox receipt.
				if err := b.DB.Write(ctx, exec("UPDATE outbox SET state='pending'")); err != nil {
					t.Fatal(err)
				}
			}
			ok, err := b.Deliver(ctx, "platform", consumer, func(ctx context.Context, tx *sql.Tx, m Message) error {
				if m.Cause != trace.Cause || m.Space != trace.Space {
					t.Fatal(m)
				}
				return exec("INSERT INTO effects VALUES('event')")(ctx, tx)
			})
			if !ok || err != nil {
				t.Fatal(ok, err)
			}
		}
	}
	count(t, b, "effects", 3)
	count(t, b, "inbox", 2)
	history, err := b.History(ctx, "east", "request")
	if err != nil || len(history) != 5 || history[0].Action != "update" {
		t.Fatal(history, err)
	}
	if foreign, err := b.History(ctx, "west", "request"); err != nil || len(foreign) != 0 {
		t.Fatal("cross-space access")
	}
}

func TestBoundedRedelivery(t *testing.T) {
	b, _ := fresh(t)
	ctx := t.Context()
	b.MaxAttempts = 2
	now := b.Now()
	b.Now = func() time.Time { return now }
	if err := b.Change(ctx, trace, "update", exec("SELECT 1"), event); err != nil {
		t.Fatal(err)
	}
	fail := errors.New("consumer error")
	deliver := func() (bool, error) {
		return b.Deliver(ctx, "platform", "count", func(ctx context.Context, tx *sql.Tx, m Message) error {
			if err := exec("INSERT INTO effects VALUES('event')")(ctx, tx); err != nil {
				t.Fatal(err)
			}
			return fail
		})
	}
	for range 2 {
		if ok, err := deliver(); !ok || !errors.Is(err, fail) {
			t.Fatal(ok, err)
		}
		if ok, err := deliver(); ok || err != nil {
			t.Fatal("no backoff")
		}
		now = now.Add(time.Hour)
	}
	if ok, err := deliver(); ok || err != nil {
		t.Fatal("unbounded retry")
	}
	count(t, b, "outbox WHERE state='review'", 1)
	count(t, b, "inbox", 0)
	count(t, b, "effects", 0)
}
