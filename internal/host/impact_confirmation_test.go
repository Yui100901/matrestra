package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Keep operation and command identical across both paths. Even a caller
// who possesses an acknowledgement cannot use it as proof of identity.
func TestImpactAndIdentityAreNotInterchangeable(t *testing.T) {
	h := rolesFixture(t)
	second := mustLogin(t, h.s, "east", "admin", testSecret)
	const op = "target.change"
	input := sensitive{"target", 2, "unlink"}
	issue := func() api.Ticket {
		t.Helper()
		x, err := h.s.Acknowledge(h.admin, op, "iam.roles", inspectCommand(input))
		if err != nil || x.Token == "" || x.ExpiresAt != h.now.Add(2*time.Minute).UnixMilli() {
			t.Fatal("issue", err)
		}
		return x
	}
	use := func(ctx context.Context, ticket api.Ticket, body sensitive, proof bool) error {
		return h.s.Run(ctx, op, "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
			if proof {
				return h.s.Consume(ctx, tx, ticket.Token, op, body)
			}
			return h.s.ConsumeImpact(ctx, tx, ticket.Token, op, body)
		})
	}
	ack := issue()
	if err := use(h.admin, ack, input, true); !errors.Is(err, access.ErrConflict) {
		t.Fatal("accepted acknowledgement as proof", err)
	}
	if err := use(second, ack, input, false); !errors.Is(err, access.ErrDenied) {
		t.Fatal("other session", err)
	}
	for _, changed := range []sensitive{{"other", 2, "unlink"}, {"target", 3, "unlink"}, {"target", 2, "delete"}} {
		if err := use(h.admin, ack, changed, false); !errors.Is(err, access.ErrConflict) {
			t.Fatal("changed target, revision or scope", err)
		}
	}
	if err := use(h.admin, ack, input, false); err != nil {
		t.Fatal(err)
	}
	if err := use(h.admin, ack, input, false); !errors.Is(err, access.ErrDenied) {
		t.Fatal("replayed", err)
	}
	verified, err := h.s.Confirm(h.admin, api.Proof{Password: testSecret}, op, "iam.roles", inspectCommand(input))
	if err != nil {
		t.Fatal(err)
	}
	if err := use(h.admin, verified, input, false); !errors.Is(err, access.ErrConflict) {
		t.Fatal("proof accepted as a different review", err)
	}
	if err := use(h.admin, verified, input, true); err != nil {
		t.Fatal(err)
	}
	ack = issue()
	if err := h.s.CancelConfirmation(h.admin, api.CancelTicket{Token: ack.Token}); err != nil {
		t.Fatal(err)
	}
	if err := use(h.admin, ack, input, false); !errors.Is(err, access.ErrDenied) {
		t.Fatal("cancelled", err)
	}
	ack = issue()
	h.now = h.now.Add(2 * time.Minute)
	if err := use(h.admin, ack, input, false); !errors.Is(err, access.ErrDenied) {
		t.Fatal("expired", err)
	}
}

func TestImpactChecksRightsAtBothSteps(t *testing.T) {
	h := rolesFixture(t)
	member, user := h.account(t, "limited")
	input := sensitive{"target", 1, "remove"}
	const op = "reference.remove"
	issue := func() (api.Ticket, error) {
		return h.s.Acknowledge(user, op, "notes.read", inspectCommand(input))
	}
	if ticket, err := issue(); !errors.Is(err, access.ErrDenied) || ticket.Token != "" {
		t.Fatal("ungranted", err)
	}
	role := h.create(t, "只读", "notes.read")
	b := h.bind(t, member, role, api.Scope{Project: "*", Environment: "*", Node: "*", Object: "*"})
	ack, err := issue()
	if err != nil {
		t.Fatal(err)
	}
	if err := h.s.Withdraw(h.admin, api.Withdrawal{ID: b.ID, Revision: b.Revision}); err != nil {
		t.Fatal(err)
	}
	err = h.s.Run(user, op, "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		return h.s.ConsumeImpact(ctx, tx, ack.Token, op, input)
	})
	if !errors.Is(err, access.ErrDenied) {
		t.Fatal("expired grant", err)
	}
}
