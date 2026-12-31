package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/store"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/device"
)

// Effect is only invoked for an authenticated, current session. Its payload
// cannot choose the subject. A denial is a safe protocol code, an error is a
// storage failure. Adapters must never perform external I/O inside Effect.
type Effect func(context.Context, *sql.Tx, contract.Subject, device.Request) (json.RawMessage, device.Code, error)

func (s *Service) lookup(ctx context.Context, tx *sql.Tx, signed device.Signed, now int64) (record, error) {
	kind, id := signed.Lookup()
	var space, node string
	var err error
	if kind == "enroll" {
		err = store.Repeated(tx).QueryRowContext(ctx, `SELECT d.space_id,d.node_id FROM device_codes c JOIN device_identities d
 ON d.id=c.device_id AND d.key_version=c.key_version WHERE c.id=?`, id).Scan(&space, &node)
	} else {
		err = store.Repeated(tx).QueryRowContext(ctx, "SELECT space_id,node_id FROM device_identities WHERE id=?", id).Scan(&space, &node)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return record{}, access.ErrDenied
	}
	if err != nil {
		return record{}, err
	}
	n, err := s.Resolve(ctx, tx, space, node)
	if err != nil {
		return record{}, err
	}
	return load(ctx, tx, space, n.Node, now)
}

// Exchange authenticates before writing a receipt. A policy rejection rolls
// back the effect savepoint only. A database error aborts the entire writer,
// including the receipt. No successful response precedes a durable commit.
func (s *Service) Exchange(ctx context.Context, packet []byte, effect Effect) (device.Response, error) {
	return s.exchange(ctx, packet, effect, Link{})
}

// ExchangeHTTPS additionally enforces channel admission inside the same
// writer as identity and message consumption. No wire field selects a gate.
func (s *Service) ExchangeHTTPS(ctx context.Context, packet []byte, effect Effect) (device.Response, error) {
	return s.exchange(ctx, packet, effect, Link{Channel: "https"})
}

func (s *Service) exchange(ctx context.Context, packet []byte, effect Effect, link Link) (reply device.Response, failure error) {
	counts := &s.Bus.Devices
	counts.Active.Add(1)
	defer func() {
		counts.Active.Add(-1)
		switch {
		case failure != nil || reply.Code == "":
			counts.Failed.Add(1)
		case reply.Code == device.OK:
			counts.Accepted.Add(1)
		case reply.Code == device.Unavailable:
			counts.Unavailable.Add(1)
		default:
			counts.Rejected.Add(1)
		}
	}()
	reject := func(code device.Code) device.Response { return device.Reply(s.Bus.Now(), device.Request{}, code) }
	if len(packet) > device.DataLimit {
		return reject(device.TooLarge), nil
	}
	envelope, err := device.Parse(packet)
	if err != nil {
		return reject(device.Invalid), nil
	}
	out := reject(device.Denied)
	var notify contract.Invalidation
	err = s.Bus.DB.WriteRepeated(ctx, func(ctx context.Context, tx *sql.Tx) error {
		err := s.Bus.Require(ctx, tx, "identity")
		if err == nil && link.Channel != "" {
			err = s.Bus.Require(ctx, tx, link.Channel)
		}
		if err != nil {
			if errors.Is(err, work.ErrUnavailable) || errors.Is(err, work.ErrFrozen) {
				out.Code = device.Unavailable
				return nil
			}
			return err
		}
		now := s.Bus.Now()
		r, err := s.lookup(ctx, tx, envelope, now.UnixMilli())
		if errors.Is(err, access.ErrDenied) {
			return nil
		}
		if err != nil {
			return err
		}
		req, err := envelope.Verify(r.public)
		if err != nil {
			return nil
		}
		if len(packet) > device.Limit(req.Operation) {
			out.Code = device.TooLarge
			return nil
		}
		if code := req.Check(now); code != device.OK {
			out.Code = code
			return nil
		}
		if link.Bound && (r.link != link.ID || r.Channel != link.Channel || !r.Online) {
			return nil
		}
		if link.Peer != "" && link.Peer != r.ID || link.Match != nil && !link.Match(req) {
			return nil
		}
		kind, kid := envelope.Lookup()
		if req.KeyVersion != r.KeyVersion || (kind == "enroll") != (req.Operation == "enroll") {
			return nil
		}
		state, _, err := s.Bus.SpaceState(ctx, tx, r.space)
		if err != nil {
			return err
		}
		if state != work.SpaceActive && (state != work.SpaceDraining || !drainReceipt(req)) {
			out.Code = device.Unavailable
			return nil
		}
		out = device.Reply(now, req, device.Denied)
		// Expired signed packets fail the freshness check before this lookup.
		// Keep receipts an additional day and trim in bounded batches.
		if _, err := store.Repeated(tx).ExecContext(ctx, `DELETE FROM device_receipts WHERE rowid IN
 (SELECT rowid FROM device_receipts WHERE expires_at<=? ORDER BY expires_at LIMIT 32)`, now.Add(-24*time.Hour).UnixMilli()); err != nil {
			return err
		}
		res, err := store.Repeated(tx).ExecContext(ctx, `INSERT INTO device_receipts(device_id,message_id,expires_at)
 VALUES(?,?,?) ON CONFLICT(device_id,message_id) DO NOTHING`, r.ID, req.ID, req.ExpiresAt)
		if err != nil {
			return err
		}
		inserted, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if inserted != 1 {
			out.Code = device.Replayed
			return nil
		}
		if _, err := tx.ExecContext(ctx, "SAVEPOINT device_effect"); err != nil {
			return err
		}
		op := operation{link: link, s: s, ctx: ctx, tx: tx, r: r, now: now.UnixMilli(), req: req, draining: state == work.SpaceDraining}
		code, err := op.run(kid, effect)
		if err != nil {
			return err
		}
		if code != device.OK {
			if _, err := tx.ExecContext(ctx, "ROLLBACK TO device_effect"); err != nil {
				return err
			}
		} else {
			notify = op.drop
			out.DeviceID, out.State, out.KeyVersion, out.Generation = r.ID, op.r.State, r.KeyVersion, op.r.Generation
			out.Body, out.Session, out.IdleUntil = op.body, op.session, op.idle
		}
		out.Code = code
		if _, err := tx.ExecContext(ctx, "RELEASE device_effect"); err != nil {
			return err
		}
		// Do not place client-supplied operation strings, identifiers, credentials
		// or arbitrary payloads in the audit stream.
		action := "identity.exchange"
		switch req.Operation {
		case "enroll", "probe", "connect", "renew", "disconnect", "diagnostic", "activate", "subscription", "heartbeat", "authorize":
			action = "identity.device." + req.Operation
		}
		trace := work.Trace{Space: r.space, Actor: r.ID, Subject: r.ID, Target: r.node, Cause: out.ID}
		outcome := "ok"
		if code != device.OK {
			outcome = "denied"
			// Only known codes from an authenticated exchange can update
			// the operator view. Invalid signatures never reach this point.
			if !out.Valid() {
				return device.ErrInvalid
			}
			if req.Generation == 0 || req.Generation == r.Generation {
				if _, err := tx.ExecContext(ctx, `INSERT INTO device_last_denials(device_id,key_version,code,at)
 VALUES(?,?,?,?) ON CONFLICT(device_id) DO UPDATE SET key_version=excluded.key_version,
 code=excluded.code,at=excluded.at`, r.ID, r.KeyVersion, code, now.UnixMilli()); err != nil {
					return err
				}
			}
		}
		return s.Bus.Audit(ctx, tx, trace, action, outcome)
	})
	if err != nil {
		return reject(device.Unavailable), err
	}
	s.notify(notify)
	return out, nil
}

// The receiving module additionally verifies the original intent, node,
// device key, session generation and exact attempt before writing a receipt.
func drainReceipt(req device.Request) bool {
	if req.Operation == "disconnect" {
		return true
	}
	var q device.ActionRequest
	return req.Operation == "action" && device.Decode(req.Body, &q) == nil && q.Valid() &&
		(q.Mode == "received" || q.Mode == "result" || q.Mode == "query")
}
