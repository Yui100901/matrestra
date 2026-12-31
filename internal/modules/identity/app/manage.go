package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"time"

	"github.com/Yui100901/matrestra/api"
	catalog "github.com/Yui100901/matrestra/internal/modules/catalog/contract"
	"github.com/Yui100901/matrestra/internal/modules/identity/contract"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type decision struct {
	Change api.DeviceChange
	Impact api.DeviceImpact
}

// Only withdrawal and interruption can proceed without granting an identity.
// In particular unban leaves the device revoked, with no usable session.
func impactOnly(action string) bool {
	switch action {
	case "offline", "revoke", "ban", "unban":
		return true
	}
	return false
}

// Heartbeats and telemetry in the same session do not change the effect.
// Still bind the ticket to the generation, channel, online status and detach.
func (x decision) ticket() decision {
	v := &x.Impact.Current
	v.LastSeen, v.IdleUntil, v.AgentLastSeen = 0, 0, 0
	v.LastDenial, v.DeniedAt = "", 0
	v.Delivery, v.DeliveryAt = "", 0
	return x
}

func permission(action string) string {
	switch action {
	case "enroll", "approve", "rotate", "offline", "revoke", "ban":
		return "identity." + action
	case "unban":
		return "identity.ban"
	}
	return ""
}

// The current identity and exact pinned node are resolved under the writer.
// Clients supply no previous state, space, principal or device identifier.
func (s *Service) inspect(ctx context.Context, tx *sql.Tx, a access.Subject, c api.DeviceChange) (decision, error) {
	x := decision{Change: c}
	point := permission(c.Action)
	if point == "" || c.NodeID == "" {
		return x, access.ErrInvalid
	}
	n, err := s.Resolve(ctx, tx, a.Space, c.NodeID)
	if err != nil {
		return x, err
	}
	if err := s.Demand(ctx, tx, point, nodes.Scope(n.Node)); err != nil {
		return x, err
	}
	now := s.Bus.Now().UnixMilli()
	v, err := load(ctx, tx, a.Space, n.Node, now)
	if err != nil {
		return x, err
	}
	if n.Revision != c.NodeRevision || c.Revision != v.Revision {
		return x, access.ErrConflict
	}
	impact := api.DeviceImpact{Current: v.Device, DropsSession: v.Online, KeyHint: v.KeyHint}
	if c.Action == "enroll" || c.Action == "rotate" {
		if c.Minutes < 1 || c.Minutes > 60 {
			return x, access.ErrInvalid
		}
		pk, err := public(c.PublicKey)
		if err != nil {
			return x, err
		}
		if v.State == "banned" || c.Action == "rotate" && v.State != "active" || c.Action == "enroll" && v.State == "active" {
			return x, access.ErrConflict
		}
		var seen bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM device_keys WHERE public_key=?)", []byte(pk)).Scan(&seen); err != nil {
			return x, err
		}
		if seen {
			return x, access.ErrConflict
		}
		impact.KeyHint = hint(pk)
		impact.State = "invited"
	} else {
		if c.Minutes != 0 || c.PublicKey != "" || c.Manual {
			return x, access.ErrInvalid
		}
		switch c.Action {
		case "approve":
			if v.State != "pending" || !v.Manual || now >= v.ExpiresAt || v.capability != n.Version {
				return x, access.ErrConflict
			}
			if v.issuer == a.Person || a.Person == "" {
				return x, access.ErrDenied
			}
			impact.State = "active"
		case "offline":
			if v.State != "active" {
				return x, access.ErrConflict
			}
			impact.State = "active"
		case "revoke", "ban":
			if v.ID == "" || v.State == "banned" || v.State == "revoked" {
				return x, access.ErrConflict
			}
			impact.State = "revoked"
			if c.Action == "ban" {
				impact.State = "banned"
			}
		case "unban":
			if v.State != "banned" {
				return x, access.ErrConflict
			}
			impact.State = "revoked"
		}
	}
	x.Impact = impact
	return x, nil
}

func (s *Service) Preview(ctx context.Context, c api.DeviceChange) (api.DeviceImpact, error) {
	var out api.DeviceImpact
	err := s.Run(ctx, "identity.preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		x, err := s.inspect(ctx, tx, a, c)
		if err == nil {
			out = x.Impact
		}
		return err
	})
	return out, err
}
func (s *Service) Review(ctx context.Context, in api.DeviceReview) (api.Ticket, error) {
	op := "identity." + in.Change.Action
	inspect := func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		x, err := s.inspect(ctx, tx, a, in.Change)
		return x.ticket(), err
	}
	if impactOnly(in.Change.Action) {
		return s.Acknowledge(ctx, op, "", inspect)
	}
	if _, err := s.Preview(ctx, in.Change); err != nil {
		return api.Ticket{}, err
	}
	return s.Confirm(ctx, in.Proof, op, "", inspect)
}

func (s *Service) Apply(ctx context.Context, in api.ApplyDevice) (api.DeviceResult, error) {
	var out api.DeviceResult
	var drop contract.Invalidation
	err := s.Run(ctx, "identity.apply", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		x, err := s.inspect(ctx, tx, a, in.Change)
		if err != nil {
			return err
		}
		op := "identity." + in.Change.Action
		if impactOnly(in.Change.Action) {
			err = s.ConsumeImpact(ctx, tx, in.Token, op, x.ticket())
		} else {
			err = s.Consume(ctx, tx, in.Token, op, x.ticket())
		}
		if err != nil {
			return err
		}
		out, drop, err = s.apply(ctx, tx, a, x)
		if err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, op, out.Device.ID)
	})
	if err != nil {
		return api.DeviceResult{}, err
	}
	s.notify(drop)
	return out, nil
}

func (s *Service) apply(ctx context.Context, tx *sql.Tx, a access.Subject, x decision) (api.DeviceResult, contract.Invalidation, error) {
	var out api.DeviceResult
	var drop contract.Invalidation
	v, c := x.Impact.Current, x.Change
	now := s.Bus.Now().UnixMilli()
	if v.ID == "" {
		v.ID = rand.Text()
	}
	next := v.KeyVersion
	if x.Impact.State == "invited" {
		next++
	}
	link := catalog.Link{Space: a.Space, Owner: "identity", Kind: "device", ID: v.ID, Target: v.Node.ID, Revision: 1}
	if v.State == "new" || v.State == "revoked" {
		if err := s.Link(ctx, tx, link); err != nil {
			return out, drop, err
		}
	} else if x.Impact.State == "revoked" {
		if err := s.Unlink(ctx, tx, link); err != nil {
			return out, drop, err
		}
	}
	if v.State == "new" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO device_identities
 (id,space_id,node_id,type_id,revision,state,key_version,generation,changed_at,reason)
 VALUES(?,?,?,?,1,'invited',1,1,?,?)`, v.ID, a.Space, v.Node.ID, v.Node.TypeID, now, c.Action); err != nil {
			return out, drop, err
		}
	} else {
		_, err := tx.ExecContext(ctx, `UPDATE device_identities SET state=?,revision=revision+1,generation=generation+1,
 key_version=?,changed_at=?,reason=? WHERE id=? AND space_id=?`, x.Impact.State, next, now, c.Action, v.ID, a.Space)
		if err != nil {
			return out, drop, err
		}
		drop = contract.Invalidation{Space: a.Space, DeviceID: v.ID, NodeID: v.Node.ID, Generation: v.Generation, At: now, Reason: c.Action}
		if err := s.invalidate(ctx, tx, drop); err != nil {
			return out, drop, err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE device_codes SET consumed_at=? WHERE device_id=? AND consumed_at IS NULL", now, v.ID); err != nil {
			return out, drop, err
		}
	}
	if x.Impact.State == "invited" {
		pub, err := public(c.PublicKey)
		if err != nil {
			return out, drop, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO device_keys(device_id,version,public_key,capability,created_at) VALUES(?,?,?,?,?)`,
			v.ID, next, []byte(pub), v.Node.Version, now); err != nil {
			return out, drop, err
		}
		id := rand.Text()
		code := id + "." + rand.Text()
		if _, err := tx.ExecContext(ctx, `INSERT INTO device_codes(id,device_id,key_version,digest,issuer,manual,expires_at)
 VALUES(?,?,?,?,?,?,?)`, id, v.ID, next, s.digest(code), a.Person, c.Manual, now+int64(c.Minutes)*time.Minute.Milliseconds()); err != nil {
			return out, drop, err
		}
		out.Code = code
	}
	current, err := load(ctx, tx, a.Space, v.Node, now)
	if err != nil {
		return out, drop, err
	}
	out.Device = current.Device
	return out, drop, nil
}

func (s *Service) invalidate(ctx context.Context, tx *sql.Tx, drop contract.Invalidation) error {
	if _, err := tx.ExecContext(ctx, "UPDATE device_sessions SET ended_at=?,reason=? WHERE device_id=? AND ended_at IS NULL", drop.At, drop.Reason, drop.DeviceID); err != nil {
		return err
	}
	if s.Invalidate != nil {
		return s.Invalidate(ctx, tx, drop)
	}
	return nil
}

func (s *Service) notify(drop contract.Invalidation) {
	if drop.DeviceID != "" && s.Disconnect != nil {
		s.Disconnect(drop)
	}
}

// A restored copy cannot revive old sessions, keys or registration codes.
// Human re-enrollment is required after reconciliation.
func BeforeResume(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM device_challenges"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE device_sessions SET ended_at=0,reason='restore' WHERE ended_at IS NULL"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE device_codes SET consumed_at=0 WHERE consumed_at IS NULL"); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE device_identities SET state='paused',reason='restore',
 generation=generation+1,revision=revision+1 WHERE state NOT IN ('revoked','banned')`)
	return err
}
