package app

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

var _ access.Authority = (*Service)(nil)

func (s *Service) Check(ctx context.Context, tx *sql.Tx, point string) error {
	a, err := s.current(ctx, tx)
	if err != nil {
		return err
	}
	return s.authorize(ctx, tx, a, point)
}

func (a identity) subject() access.Subject {
	return access.Subject{Space: a.space.ID, Member: a.member.ID, Principal: a.principal, Person: a.person, MemberRevision: a.member.Revision}
}

func (s *Service) Run(ctx context.Context, action, permission string, do access.Command) error {
	return s.transact(ctx, action, permission, func(ctx context.Context, tx *sql.Tx, a identity) error {
		if !spaceSettlement(action) {
			if err := s.bus.RequireSpace(ctx, tx, a.space.ID); err != nil {
				return err
			}
		}
		return do(ctx, tx, a.subject())
	}, s.bus.DB.Write)
}

type localReadKey struct{}
type localReadScope struct {
	service *Service
	tx      *sql.Tx
	space   string
}

// LocalRead has no writer connection and cannot grant a subsequent dispatch.
func (s *Service) LocalRead(ctx context.Context, action, permission string, do access.Command) error {
	return s.view(ctx, action, permission, func(ctx context.Context, tx *sql.Tx, a identity) error {
		read := localReadScope{s, tx, a.space.ID}
		return do(context.WithValue(ctx, localReadKey{}, read), tx, a.subject())
	})
}

// Looking up a stored record's owner in a local reader still requires live
// grants. The exemption never follows the caller to a writer or another space.
func (s *Service) requireDispatchSpace(ctx context.Context, tx *sql.Tx, space string) error {
	if read, ok := ctx.Value(localReadKey{}).(localReadScope); ok && read == (localReadScope{s, tx, space}) {
		return nil
	}
	return s.bus.RequireSpace(ctx, tx, space)
}

// The owning service resolves concrete object scope. Only ordinary resource
// permissions are eligible; approvals and licensed actions have their own gates.
func (s *Service) ScopeFilter(ctx context.Context, tx *sql.Tx, point string) (access.Filter, error) {
	a, err := s.current(ctx, tx)
	if err != nil {
		return nil, err
	}
	return s.scopeFilterFor(ctx, tx, a, point)
}

// Recheck is restricted to a recorded person in the caller's own space.
// It cannot create a session or delegate any of that person's permissions.
func (s *Service) Recheck(ctx context.Context, tx *sql.Tx, record access.Subject, permission, point string) (access.Filter, error) {
	caller, err := s.current(ctx, tx)
	if err != nil {
		return nil, err
	}
	if caller.mustChange || caller.space.ID != record.Space || record.Person == "" {
		return nil, ErrDenied
	}
	if permission == "" {
		return nil, ErrDenied
	}
	return s.recorded(ctx, tx, record, permission, point)
}

// Background has no browser session. The actor comes from the job's durable
// record, never from an HTTP request or a saved permission result.
func (s *Service) Background(ctx context.Context, tx *sql.Tx, record access.Subject, point string, target api.Scope) error {
	if err := s.requireDispatchSpace(ctx, tx, record.Space); err != nil {
		return err
	}
	allow, err := s.recorded(ctx, tx, record, "", point)
	if err != nil {
		return err
	}
	if !allow(target) {
		return ErrDenied
	}
	return nil
}

// BackgroundSpace accepts only space permissions for a live, recorded member.
// An empty object filter here never grants an object permission.
func (s *Service) BackgroundSpace(ctx context.Context, tx *sql.Tx, record access.Subject, permission string) error {
	if err := s.requireDispatchSpace(ctx, tx, record.Space); err != nil {
		return err
	}
	p := s.catalog.byID[permission]
	if p.Policy != "ordinary" || p.Scope != "space" {
		return ErrDenied
	}
	// A wave also rechecks its operator and reviewer for each target. Read
	// only this ordinary whole-space point in the scoped writer. GrantStamp
	// validates the live member and the time window even on a cache hit.
	if s.grantReadsFor(ctx, tx) != nil {
		_, err := s.GrantStamp(ctx, tx, record, access.ObjectCheck{Point: permission})
		return err
	}
	_, err := s.recorded(ctx, tx, record, permission, "")
	return err
}

func (s *Service) recorded(ctx context.Context, tx *sql.Tx, record access.Subject, permission, point string) (access.Filter, error) {
	if record.Person == "" || record.MemberRevision < 1 {
		return nil, ErrDenied
	}
	actor, err := liveMember(ctx, tx, record.Space, record.Member)
	if err != nil {
		return nil, err
	}
	if actor.person != record.Person || actor.principal != record.Principal || actor.member.Kind != "person" {
		return nil, ErrDenied
	}
	if record.MemberRevision != actor.member.Revision {
		return nil, ErrDenied
	}
	if permission != "" {
		if err := s.authorize(ctx, tx, actor, permission); err != nil {
			return nil, err
		}
	}
	if point == "" && permission != "" {
		return func(api.Scope) bool { return false }, nil
	}
	return s.scopeFilterFor(ctx, tx, actor, point)
}

func (s *Service) scopeFilterFor(ctx context.Context, tx *sql.Tx, a identity, point string) (access.Filter, error) {
	p := s.catalog.byID[point]
	if p.Policy != "ordinary" || p.Scope != "object" {
		return nil, ErrDenied
	}
	grants, err := s.grantsForObject(ctx, tx, a, point)
	if err != nil {
		return nil, err
	}
	return func(sc api.Scope) bool {
		if !domain.Valid(sc, false) {
			return false
		}
		now := s.bus.Now().UnixMilli()
		for _, g := range grants {
			if domain.Active(now, g.StartsAt, g.EndsAt) && domain.Covers(g.Scope, sc) {
				return true
			}
		}
		return false
	}, nil
}

func (s *Service) Demand(ctx context.Context, tx *sql.Tx, point string, target api.Scope) error {
	allow, err := s.ScopeFilter(ctx, tx, point)
	if err != nil {
		return err
	}
	if !allow(target) {
		return ErrDenied
	}
	return nil
}

// Bind the purpose even when a service has the same operation name and
// command shape for both a routine change and a privileged one.
type confirmationKind string

const (
	identityProof confirmationKind = "sensitive-v1"
	impactReview  confirmationKind = "impact-v1"
)

func (kind confirmationKind) audit(action string) string {
	if kind == impactReview {
		return "impact." + action
	}
	return "confirmation." + action
}

func (s *Service) commandMAC(a identity, kind confirmationKind, action string, command any) ([]byte, error) {
	h := hmac.New(sha256.New, s.impactKey)
	if err := json.NewEncoder(h).Encode([]any{kind, a.version(), a.subject(), action, command}); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}

// Confirm verifies the password outside the writer. The original session,
// authority and typed command are checked again under the single writer.
func (s *Service) Confirm(ctx context.Context, proof api.Proof, action, permission string, inspect access.Inspect) (api.Ticket, error) {
	if action == "" || inspect == nil {
		return api.Ticket{}, ErrInvalid
	}
	if err := s.Verify(ctx, proof.Password); err != nil {
		return api.Ticket{}, err
	}
	return s.issueConfirmation(ctx, identityProof, proof.Code, action, permission, inspect)
}

// Acknowledge is deliberately not an HTTP endpoint. The feature must select
// this path from trusted operation semantics and inspect the live effects.
func (s *Service) Acknowledge(ctx context.Context, action, permission string, inspect access.Inspect) (api.Ticket, error) {
	if action == "" || inspect == nil {
		return api.Ticket{}, ErrInvalid
	}
	return s.issueConfirmation(ctx, impactReview, "", action, permission, inspect)
}

func (s *Service) issueConfirmation(ctx context.Context, kind confirmationKind, code, action, permission string, inspect access.Inspect) (api.Ticket, error) {
	var out api.Ticket
	err := s.run(ctx, kind.audit("issue"), permission, func(ctx context.Context, tx *sql.Tx, a identity) error {
		if action != "space.transition" && !spaceSettlement(action) {
			if err := s.bus.RequireSpace(ctx, tx, a.space.ID); err != nil {
				return err
			}
		}
		if kind == identityProof {
			ok, err := s.claimFactor(ctx, tx, a, code, false)
			if err != nil || !ok {
				return err
			}
		}
		body, err := inspect(ctx, tx, a.subject())
		if err != nil {
			return err
		}
		mac, err := s.commandMAC(a, kind, action, body)
		if err != nil {
			return err
		}
		now := s.bus.Now()
		if _, err := tx.ExecContext(ctx, "DELETE FROM iam_confirmations WHERE expires_at<=?", now.UnixMilli()); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM iam_confirmations WHERE session_id=?", a.session).Scan(&count); err != nil {
			return err
		}
		if count >= 16 {
			return ErrLimit
		}
		out = api.Ticket{Token: rand.Text(), ExpiresAt: min(a.expiry, now.Add(2*time.Minute).UnixMilli())}
		key := sha256.Sum256([]byte(out.Token))
		if _, err := tx.ExecContext(ctx, "INSERT INTO iam_confirmations VALUES(?,?,?,?,?,?)", key[:], a.session, action, permission, mac, out.ExpiresAt); err != nil {
			return err
		}
		return s.bus.Audit(ctx, tx, a.trace(action), kind.audit("issue"), "ok")
	})
	if err != nil {
		return api.Ticket{}, err
	}
	if out.Token == "" {
		return api.Ticket{}, ErrDenied
	}
	return out, nil
}

func (s *Service) Consume(ctx context.Context, tx *sql.Tx, token, action string, command any) error {
	return s.consumeConfirmation(ctx, tx, identityProof, token, action, command)
}

func (s *Service) ConsumeImpact(ctx context.Context, tx *sql.Tx, token, action string, command any) error {
	return s.consumeConfirmation(ctx, tx, impactReview, token, action, command)
}

func (s *Service) consumeConfirmation(ctx context.Context, tx *sql.Tx, kind confirmationKind, token, action string, command any) error {
	if token == "" || len(token) > 128 {
		return ErrDenied
	}
	a, err := s.current(ctx, tx)
	if err != nil {
		return err
	}
	if a.mustChange {
		return ErrDenied
	}
	mac, err := s.commandMAC(a, kind, action, command)
	if err != nil {
		return err
	}
	var stored []byte
	var point string
	key := sha256.Sum256([]byte(token))
	err = tx.QueryRowContext(ctx, `SELECT command_mac,permission FROM iam_confirmations
 WHERE token_hash=? AND session_id=? AND operation=? AND expires_at>?`, key[:], a.session, action, s.bus.Now().UnixMilli()).Scan(&stored, &point)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrDenied
	}
	if err != nil {
		return err
	}
	if point != "" {
		if err := s.authorize(ctx, tx, a, point); err != nil {
			return err
		}
	}
	if !hmac.Equal(mac, stored) {
		return ErrConflict
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM iam_confirmations WHERE token_hash=?", key[:]); err != nil {
		return err
	}
	return s.bus.Audit(ctx, tx, a.trace(action), kind.audit("consume"), "ok")
}

func (s *Service) CancelConfirmation(ctx context.Context, in api.CancelTicket) error {
	return s.run(ctx, "confirmation.cancel", "", func(ctx context.Context, tx *sql.Tx, a identity) error {
		key := sha256.Sum256([]byte(in.Token))
		if _, err := tx.ExecContext(ctx, "DELETE FROM iam_confirmations WHERE session_id=? AND token_hash=?", a.session, key[:]); err != nil {
			return err
		}
		return s.bus.Audit(ctx, tx, a.trace("iam"), "confirmation.cancel", "ok")
	})
}
