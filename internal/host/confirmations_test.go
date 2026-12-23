package host

import (
	"context"
	"database/sql"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type sensitive struct {
	ID      string
	Version int
	Effect  string
}

func inspectCommand(v sensitive) access.Inspect {
	return func(context.Context, *sql.Tx, access.Subject) (any, error) { return v, nil }
}

func TestSensitiveConfirmationFences(t *testing.T) {
	h := rolesFixture(t)
	_, other := h.account(t, "operator")
	also := mustLogin(t, h.s, "east", "admin", testSecret)
	input := sensitive{"alpha", 3, "pause"}
	const op = "operation.pause"
	issue := func() api.Ticket {
		t.Helper()
		x, err := h.s.Confirm(h.admin, api.Proof{Password: testSecret}, op, "iam.roles", inspectCommand(input))
		if err != nil || x.Token == "" || x.ExpiresAt != h.now.Add(2*time.Minute).UnixMilli() {
			t.Fatal("issue", err)
		}
		return x
	}
	use := func(ctx context.Context, ticket api.Ticket, action string, body sensitive, after error) error {
		return h.s.Run(ctx, action, "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
			if err := h.s.Consume(ctx, tx, ticket.Token, action, body); err != nil {
				return err
			}
			return after
		})
	}
	x := issue()
	for _, ctx := range []context.Context{other, also} {
		if !errors.Is(use(ctx, x, op, input, nil), access.ErrDenied) {
			t.Fatal("wrong subject or session")
		}
	}
	if !errors.Is(use(h.admin, x, "operation.allow", input, nil), access.ErrDenied) {
		t.Fatal("wrong operation")
	}
	for _, body := range []sensitive{{"beta", 3, "pause"}, {"alpha", 4, "pause"}, {"alpha", 3, "resume"}} {
		if !errors.Is(use(h.admin, x, op, body, nil), access.ErrConflict) {
			t.Fatal("changed effect")
		}
	}
	if err := h.s.CancelConfirmation(other, api.CancelTicket{Token: x.Token}); err != nil {
		t.Fatal(err)
	}
	rollback := errors.New("test abort")
	if !errors.Is(use(h.admin, x, op, input, rollback), rollback) {
		t.Fatal("effect failure")
	}
	var count atomic.Int32
	done := make(chan error, 2)
	for range 2 {
		go func() {
			err := use(h.admin, x, op, input, nil)
			if err == nil {
				count.Add(1)
			}
			done <- err
		}()
	}
	for range 2 {
		if err := <-done; err != nil && !errors.Is(err, access.ErrDenied) {
			t.Fatal(err)
		}
	}
	if count.Load() != 1 {
		t.Fatal("ticket was lost on rollback or used twice")
	}
	x = issue()
	if err := h.s.CancelConfirmation(h.admin, api.CancelTicket{Token: x.Token}); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(use(h.admin, x, op, input, nil), access.ErrDenied) {
		t.Fatal("cancelled")
	}
	x = issue()
	h.now = h.now.Add(2 * time.Minute)
	if !errors.Is(use(h.admin, x, op, input, nil), access.ErrDenied) {
		t.Fatal("expired")
	}
	x = issue()
	h.create(t, "修订变化", "notes.logs")
	if !errors.Is(use(h.admin, x, op, input, nil), access.ErrConflict) {
		t.Fatal("authorization changed")
	}
}

func TestReauthenticationThrottlesAcrossSessions(t *testing.T) {
	h := rolesFixture(t)
	other := mustLogin(t, h.s, "east", "admin", testSecret)
	for range 5 {
		if err := h.s.Verify(h.admin, "invalid"); !errors.Is(err, access.ErrDenied) {
			t.Fatal(err)
		}
	}
	if err := h.s.Verify(other, testSecret); !errors.Is(err, access.ErrLimit) {
		t.Fatal(err)
	}
	// A separate bucket must not lock out the sign-in path.
	mustLogin(t, h.s, "east", "admin", testSecret)
	h.now = h.now.Add(time.Minute)
	if err := h.s.Verify(h.admin, testSecret); err != nil {
		t.Fatal(err)
	}
}

func TestSensitiveConfirmationRevalidatesRights(t *testing.T) {
	h := rolesFixture(t)
	member, user := h.account(t, "helper")
	role := h.create(t, "只读", "notes.read")
	b := h.bind(t, member, role, api.Scope{Project: "*", Environment: "*", Node: "*", Object: "*"})
	in := sensitive{"reference", 1, "probe"}
	x, err := h.s.Confirm(user, api.Proof{Password: testSecret + "-rotated"}, "reference.probe", "notes.read", inspectCommand(in))
	if err != nil {
		t.Fatal(err)
	}
	if err := h.s.Withdraw(h.admin, api.Withdrawal{ID: b.ID, Revision: b.Revision}); err != nil {
		t.Fatal(err)
	}
	err = h.s.Run(user, "reference.probe", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		return h.s.Consume(ctx, tx, x.Token, "reference.probe", in)
	})
	if !errors.Is(err, access.ErrDenied) {
		t.Fatal("withdrawn permission still valid", err)
	}
}
