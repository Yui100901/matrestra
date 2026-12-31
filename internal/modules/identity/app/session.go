package app

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/platform/store"
	"github.com/Yui100901/matrestra/protocol/device"
)

type operation struct {
	draining bool
	link     Link
	s        *Service
	ctx      context.Context
	tx       *sql.Tx
	now      int64
	r        record
	req      device.Request
	body     json.RawMessage
	session  string
	idle     int64
	drop     contract.Invalidation
}

func (o *operation) run(kid string, effect Effect) (device.Code, error) {
	q, r := o.req, o.r
	if o.link.Channel == "" {
		o.link.Channel = "https"
	}
	if q.Capability != r.Node.Version || r.Node.TypeID == "builtin.server" && r.capability != q.Capability {
		return device.Denied, nil
	}
	if q.Operation == "enroll" {
		return o.enroll(kid)
	}
	if r.State != "active" {
		return device.Denied, nil
	}
	if q.Operation == "probe" {
		if q.Session != "" || q.Generation != 0 || device.Decode(q.Body, &struct{}{}) != nil {
			return device.Invalid, nil
		}
		return o.probe()
	}
	if q.Generation != r.Generation {
		return device.Denied, nil
	}
	if q.Operation == "connect" {
		return o.connect()
	}
	if q.Session == "" || r.IdleUntil <= o.now {
		return device.Denied, nil
	}
	var ref string
	err := store.Repeated(o.tx).QueryRowContext(o.ctx, `SELECT id FROM device_sessions WHERE device_id=? AND generation=? AND key_version=?
 AND ended_at IS NULL AND idle_until>? AND channel=? AND link=? AND detached_at=0`, r.ID, r.Generation, r.KeyVersion, o.now, o.link.Channel, o.link.ID).Scan(&ref)
	if errors.Is(err, sql.ErrNoRows) {
		return device.Denied, nil
	}
	if err != nil {
		return "", err
	}
	if q.Session != ref {
		return device.Denied, nil
	}
	switch q.Operation {
	case "disconnect", "renew":
		if device.Decode(q.Body, &struct{}{}) != nil {
			return device.Invalid, nil
		}
		if q.Operation == "disconnect" {
			return device.OK, o.advance("disconnect")
		}
	default:
		if q.Operation == "diagnostic" && (!r.AgentDiagnostics || !r.NodeAgent || r.Channel != "https" || r.Node.TypeID != "builtin.server") {
			return device.BusinessDenied, nil
		}
		if effect == nil {
			return device.Unsupported, nil
		}
		if r.Node.TypeID == "builtin.server" && r.Node.Version == 2 && (q.Operation == "property" || q.Operation == "event") && !r.AgentMetrics {
			return device.BusinessDenied, nil
		}
		subject := contract.Subject{Channel: o.link.Channel, Space: r.space, NodeID: r.node, TypeID: r.typeID, DeviceID: r.ID, SessionID: ref,
			KeyVersion: r.KeyVersion, Generation: r.Generation, Capability: r.Node.Version, IdleUntil: r.IdleUntil}
		body, code, err := effect(o.ctx, o.tx, subject, q)
		if err != nil || code != device.OK {
			return code, err
		}
		if milestone := delivery(q, body); milestone != "" {
			if _, err := o.tx.ExecContext(o.ctx, "UPDATE device_sessions SET delivery=?,delivery_at=? WHERE id=? AND ended_at IS NULL", milestone, o.now, ref); err != nil {
				return "", err
			}
		}
		o.body = body
	}
	o.session = ref
	if o.draining {
		o.idle = r.IdleUntil
		return device.OK, nil
	}
	o.idle = o.now + device.SessionIdle.Milliseconds()
	res, err := store.Repeated(o.tx).ExecContext(o.ctx, `UPDATE device_sessions SET last_seen=?,idle_until=?
 WHERE id=? AND generation=? AND ended_at IS NULL AND idle_until>?`, o.now, o.idle, ref, r.Generation, o.now)
	if err != nil {
		return "", err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return device.Denied, err
	}
	return device.OK, nil
}

func (o *operation) enroll(kid string) (device.Code, error) {
	var input device.Enrollment
	q, r := o.req, o.r
	if q.Session != "" || q.Generation != 0 || device.Decode(q.Body, &input) != nil {
		return device.Invalid, nil
	}
	if input.Server && (input.Software != nil || r.Node.Kind != "server" || o.link.Channel != "https") {
		return device.Denied, nil
	}
	ref, _, ok := strings.Cut(input.Code, ".")
	if !ok || ref != kid || r.State != "invited" || r.capability != q.Capability || input.Space != r.space || input.TypeID != r.typeID || r.ExpiresAt <= o.now {
		return device.Denied, nil
	}
	var digest []byte
	err := o.tx.QueryRowContext(o.ctx, `SELECT digest FROM device_codes WHERE id=? AND device_id=? AND key_version=?
 AND expires_at>? AND consumed_at IS NULL`, kid, r.ID, r.KeyVersion, o.now).Scan(&digest)
	if errors.Is(err, sql.ErrNoRows) {
		return device.Denied, nil
	}
	if err != nil {
		return "", err
	}
	if !hmac.Equal(digest, o.s.digest(input.Code)) {
		return device.Denied, nil
	}
	if ref := input.Software; ref != nil {
		if ref.InstallationID == "" || ref.ReleaseID == "" {
			return device.Invalid, nil
		}
		if o.s.EnrollSoftware == nil {
			return device.Unsupported, nil
		}
		// Enrollment precedes any live session. Its authority record has
		// neither a session ID nor a selected delivery channel yet.
		d := contract.Subject{Space: r.space, DeviceID: r.ID, NodeID: r.node, TypeID: r.typeID,
			Generation: r.Generation, KeyVersion: r.KeyVersion, Capability: r.capability}
		if code, err := o.s.EnrollSoftware(o.ctx, o.tx, d, *ref); code != device.OK || err != nil {
			return code, err
		}
	}
	if _, err := o.tx.ExecContext(o.ctx, "UPDATE device_codes SET consumed_at=? WHERE id=?", o.now, kid); err != nil {
		return "", err
	}
	o.r.State = "active"
	if r.Manual {
		o.r.State = "pending"
	}
	_, err = o.tx.ExecContext(o.ctx, `UPDATE device_identities SET state=?,revision=revision+1,
 reason='proof',changed_at=? WHERE id=?`, o.r.State, o.now, r.ID)
	return device.OK, err
}

// A probe establishes no session. A fresh server nonce tied to the current
// generation prevents a delayed, pre-signed connect from undoing a kick.
func (o *operation) probe() (device.Code, error) {
	challenge := device.Challenge{Nonce: rand.Text(), ExpiresAt: o.now + device.Lifetime.Milliseconds()}
	digest := o.proof(challenge.Nonce)
	_, err := o.tx.ExecContext(o.ctx, `INSERT INTO device_challenges(device_id,generation,digest,expires_at) VALUES(?,?,?,?)
 ON CONFLICT(device_id) DO UPDATE SET generation=excluded.generation,digest=excluded.digest,expires_at=excluded.expires_at`,
		o.r.ID, o.r.Generation, digest[:], challenge.ExpiresAt)
	if err != nil {
		return "", err
	}
	o.body, err = json.Marshal(challenge)
	return device.OK, err
}
func (o *operation) proof(nonce string) [32]byte {
	return sha256.Sum256([]byte(o.link.Channel + "\x00" + o.link.ID + "\x00" + nonce))
}
func (o *operation) connect() (device.Code, error) {
	var input device.Connect
	if o.req.Session != "" || device.Decode(o.req.Body, &input) != nil || input.Nonce == "" {
		return device.Invalid, nil
	}
	// The node agent never takes over a live session, even when the
	// same local identity was accidentally restored on another machine.
	if input.Diagnostics && (!input.ExclusiveServer || o.r.Node.TypeID != "builtin.server" || (o.req.Capability != 1 && o.req.Capability != 2)) {
		return device.Denied, nil
	}
	if input.Metrics && (!input.ExclusiveServer || o.r.Node.TypeID != "builtin.server" || o.req.Capability != 2) {
		return device.Denied, nil
	}
	if input.ExclusiveServer {
		if o.r.Node.Kind != "server" || o.link.Channel != "https" {
			return device.Denied, nil
		}
		if o.r.Online {
			return device.Conflict, nil
		}
	}
	var expected []byte
	err := o.tx.QueryRowContext(o.ctx, "SELECT digest FROM device_challenges WHERE device_id=? AND generation=? AND expires_at>?", o.r.ID, o.r.Generation, o.now).Scan(&expected)
	if errors.Is(err, sql.ErrNoRows) {
		return device.Denied, nil
	}
	if err != nil {
		return "", err
	}
	actual := o.proof(input.Nonce)
	if !hmac.Equal(expected, actual[:]) {
		return device.Denied, nil
	}
	if err := o.advance("connect"); err != nil {
		return "", err
	}
	o.session = rand.Text()
	o.idle = o.now + device.SessionIdle.Milliseconds()
	_, err = o.tx.ExecContext(o.ctx, `INSERT INTO device_sessions(id,device_id,key_version,generation,issued_at,last_seen,idle_until,channel,link,node_agent,agent_metrics,agent_diagnostics)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, o.session, o.r.ID, o.r.KeyVersion, o.r.Generation, o.now, o.now, o.idle, o.link.Channel, o.link.ID, input.ExclusiveServer, input.Metrics, input.Diagnostics)
	return device.OK, err
}
func (o *operation) advance(reason string) error {
	o.drop = contract.Invalidation{Space: o.r.space, DeviceID: o.r.ID, NodeID: o.r.node, Generation: o.r.Generation, Reason: reason, At: o.now}
	o.r.Generation++
	if _, err := o.tx.ExecContext(o.ctx, `UPDATE device_identities SET generation=?,revision=revision+1,reason=?,changed_at=? WHERE id=?`, o.r.Generation, reason, o.now, o.r.ID); err != nil {
		return err
	}
	if _, err := o.tx.ExecContext(o.ctx, "DELETE FROM device_challenges WHERE device_id=?", o.r.ID); err != nil {
		return err
	}
	return o.s.invalidate(o.ctx, o.tx, o.drop)
}
