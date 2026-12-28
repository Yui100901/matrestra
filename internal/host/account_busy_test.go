package host

import (
	"context"
	"database/sql"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

// A separate connection holds the same lock as an out-of-process writer.
// Reads must authorize against a fresh snapshot even while writes are blocked.
func TestAccountReadDuringWrite(t *testing.T) {
	h := featureFixture(t)
	ctx := t.Context()
	before, err := h.s.Me(h.admin)
	if err != nil {
		t.Fatal(err)
	}
	var name string
	if err = h.db.Read().QueryRowContext(ctx, "SELECT file FROM pragma_database_list WHERE name='main'").Scan(&name); err != nil {
		t.Fatal(err)
	}
	busy, err := sql.Open("sqlite", name)
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	busy.SetMaxOpenConns(1)
	if _, err = busy.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	after, err := h.s.Me(h.admin)
	if err != nil || before.Member.ID != after.Member.ID || len(after.Permissions) == 0 || after.ViewKey != before.ViewKey {
		t.Fatal("account unavailable during writer contention", err)
	}
	if _, err = h.s.Capabilities(h.admin); err != nil {
		t.Fatal(err)
	}
	if sessions, err := h.s.Sessions(h.admin); err != nil || len(sessions) != 1 {
		t.Fatal(err, len(sessions))
	}
	calls := 0
	err = h.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error { calls++; return nil })
	if !store.IsBusy(err) || calls != 0 {
		t.Fatal("writer was retried or misclassified", err, calls)
	}
	reply := httptest.NewRecorder()
	reply.Header().Set(httpx.RequestID, "read-busy")
	httpx.Reply(reply, nil, err)
	if reply.Code != 503 || !strings.Contains(reply.Body.String(), "storage_busy") || !strings.Contains(reply.Body.String(), "read-busy") || strings.Contains(reply.Body.String(), name) || strings.Contains(reply.Body.String(), "SQLITE") {
		t.Fatal(reply.Code, reply.Body.String())
	}
	if _, err = busy.ExecContext(ctx, "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	if _, err = h.s.Me(h.admin); err != nil {
		t.Fatal(err)
	}
	if err = h.s.Logout(h.admin); err != nil {
		t.Fatal(err)
	}
	if me, err := h.s.Me(h.admin); !errors.Is(err, access.ErrSession) || me.Member.ID != "" {
		t.Fatal("stale session", err)
	}
	if _, err = h.s.Capabilities(h.admin); !errors.Is(err, access.ErrSession) {
		t.Fatal("stale capabilities", err)
	}
}
