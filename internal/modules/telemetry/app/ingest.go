// Package app validates observations in the device exchange transaction.
package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	identity "github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/modules/telemetry/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/device"
)

type Service struct {
	access.Runtime
	Inventory  func(context.Context, *sql.Tx, string) ([]api.Node, error)
	Resolve    func(context.Context, *sql.Tx, string, string) (api.NodeDetail, error)
	Generation func(context.Context, *sql.Tx, string, api.Node) (int64, error)
	Policy     func(api.NodeSchema, string, string, json.RawMessage) (freshSeconds int64, licensed, valid bool)
	Grant      func(context.Context, *sql.Tx, identity.Subject, device.Authorization) (device.Code, error)
	// Forward receives only live, new facts. It may persist work, never do I/O.
	Forward func(context.Context, *sql.Tx, contract.Fact) error
}

func (s *Service) Effect(ctx context.Context, tx *sql.Tx, d identity.Subject, q device.Request) (json.RawMessage, device.Code, error) {
	if q.Operation != "property" && q.Operation != "event" {
		return nil, device.Unsupported, nil
	}
	if err := s.Bus.Require(ctx, tx, "telemetry"); err != nil {
		if errors.Is(err, work.ErrUnavailable) || errors.Is(err, work.ErrFrozen) {
			return nil, device.Unavailable, nil
		}
		return nil, "", err
	}
	var v device.Observation
	now := s.Bus.Now().UnixMilli()
	if device.Decode(q.Body, &v) != nil || !v.Valid() || v.SampledAt > now {
		return nil, device.Invalid, nil
	}
	n, err := s.Resolve(ctx, tx, d.Space, d.NodeID)
	if errors.Is(err, access.ErrDenied) {
		return nil, device.Denied, nil
	}
	if err != nil {
		return nil, "", err
	}
	if n.TypeID != d.TypeID || n.Version != d.Capability || n.ID != d.NodeID || n.Retired {
		return nil, device.Denied, nil
	}
	fresh, licensed, ok := s.Policy(n.Schema, q.Operation, v.Key, v.Value)
	if !ok {
		return nil, device.Invalid, nil
	}
	if licensed {
		if s.Grant == nil || v.Binding == nil {
			return nil, device.BusinessDenied, nil
		}
		code, err := s.Grant(ctx, tx, d, device.Authorization{Binding: *v.Binding, Feature: device.Feature{Key: q.Operation + "." + v.Key, Capability: n.Version}})
		if err != nil || code != device.OK {
			return nil, code, err
		}
	} else if v.Binding != nil {
		return nil, device.Invalid, nil
	}
	receipt, err := s.store(ctx, tx, d, n.Node, q.Operation, v, now, v.SampledAt+fresh*1000)
	if errors.Is(err, access.ErrConflict) {
		return nil, device.Conflict, nil
	}
	if err != nil {
		return nil, "", err
	}
	body, err := json.Marshal(receipt)
	return body, device.OK, err
}

// The business key crosses sessions and transports. Authorization above is
// always checked first, including on a duplicate. No binding is persisted.
func (s *Service) store(ctx context.Context, tx *sql.Tx, d identity.Subject, n api.Node, kind string, v device.Observation, now, until int64) (device.Stored, error) {
	receipt := device.Stored{ID: v.ID}
	v.Binding = nil
	raw, err := json.Marshal([]any{n.TypeID, n.Version, kind, v})
	if err != nil {
		return receipt, err
	}
	hash := sha256.Sum256(raw)
	var previous []byte
	err = tx.QueryRowContext(ctx, `SELECT id,digest,disposition FROM telemetry_records WHERE space_id=? AND device_id=? AND observation_id=?`, d.Space, d.DeviceID, v.ID).Scan(&receipt.RecordID, &previous, &receipt.Disposition)
	if err == nil {
		if !bytes.Equal(hash[:], previous) {
			return receipt, access.ErrConflict
		}
		receipt.Duplicate = true
		return receipt, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return receipt, err
	}
	latest, err := Latest(ctx, tx, d.Space, n, kind, v.Key, now)
	if err != nil {
		return receipt, err
	}
	reason := ""
	switch {
	case v.History:
		reason = "history"
	case v.Retained:
		reason = "retained"
	case v.Quality != "good":
		reason = "quality"
	case until <= now:
		reason = "stale"
	case latest != nil && (v.SampledAt <= latest.SampledAt || d.Generation < latest.Generation || d.Generation == latest.Generation && v.Sequence <= latest.Sequence):
		reason = "order"
	}
	receipt.RecordID, receipt.Disposition = rand.Text(), "current"
	if kind == "event" {
		receipt.Disposition = "event"
	}
	if reason != "" {
		receipt.Disposition = "history"
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO telemetry_records
 (id,space_id,node_id,type_id,capability,device_id,observation_id,digest,generation,sequence,kind,field,sampled_at,received_at,fresh_until,quality,disposition,reason,value_json)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		receipt.RecordID, d.Space, n.ID, n.TypeID, n.Version, d.DeviceID, v.ID, hash[:], d.Generation, v.Sequence, kind, v.Key, v.SampledAt, now, until, v.Quality, receipt.Disposition, reason, string(v.Value))
	if err != nil {
		return receipt, err
	}
	if reason == "" && s.Forward != nil {
		seq, err := res.LastInsertId()
		if err != nil {
			return receipt, err
		}
		err = s.Forward(ctx, tx, contract.Fact{Space: d.Space, Node: n, Reading: api.Reading{ID: receipt.RecordID, Cursor: seq, TypeID: n.TypeID, Capability: n.Version, Key: v.Key, Kind: kind, ValueJSON: string(v.Value), SampledAt: v.SampledAt, ReceivedAt: now, FreshUntil: until, Quality: v.Quality, Generation: d.Generation, Sequence: v.Sequence, Disposition: receipt.Disposition}})
		if err != nil {
			return receipt, err
		}
	}
	return receipt, nil
}
