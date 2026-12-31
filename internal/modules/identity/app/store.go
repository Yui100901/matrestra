// Package app owns registration, key generations and device sessions.
package app

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"

	"github.com/Yui100901/matrestra/api"
	catalog "github.com/Yui100901/matrestra/internal/modules/catalog/contract"
	"github.com/Yui100901/matrestra/internal/modules/identity/contract"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/store"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/device"
)

const KeyPurpose = "device-enrollment-v1"

type Providers struct {
	OverviewSources OverviewSources
	EnrollSoftware  func(context.Context, *sql.Tx, contract.Subject, device.SoftwareRef) (device.Code, error)
	Inventory       func(context.Context, *sql.Tx, string) ([]api.Node, error)
	Resolve         func(context.Context, *sql.Tx, string, string) (api.NodeDetail, error)
	Link, Unlink    func(context.Context, *sql.Tx, catalog.Link) error
	// Invalidate runs inside the same transaction. Transport close is notified
	// only after commit. All effects recheck the durable generation.
	Invalidate func(context.Context, *sql.Tx, contract.Invalidation) error
	Disconnect func(contract.Invalidation)
}
type Service struct {
	access.Runtime
	Providers
	key [32]byte
}

func New(rt access.Runtime, p Providers, key []byte) (*Service, error) {
	if rt.Bus == nil || rt.Authority == nil || p.Inventory == nil || p.Resolve == nil || p.Link == nil || p.Unlink == nil || len(key) != 32 {
		return nil, access.ErrInvalid
	}
	return &Service{rt, p, [32]byte(key)}, nil
}

func public(text string) (ed25519.PublicKey, error) {
	b, err := base64.RawURLEncoding.Strict().DecodeString(text)
	if err != nil || len(b) != ed25519.PublicKeySize || base64.RawURLEncoding.EncodeToString(b) != text {
		return nil, access.ErrInvalid
	}
	return ed25519.PublicKey(b), nil
}
func hint(key []byte) string {
	sum := sha256.Sum256(key)
	return hex.EncodeToString(sum[:8])
}
func (s *Service) digest(value string) []byte {
	h := hmac.New(sha256.New, s.key[:])
	h.Write([]byte(value))
	return h.Sum(nil)
}

type record struct {
	api.Device
	space, node, typeID, issuer, link string
	capability                        int64
	public                            ed25519.PublicKey
}

const projection = `SELECT d.space_id,d.node_id,d.type_id,d.id,d.revision,d.state,d.key_version,d.generation,d.reason,
 k.public_key,k.capability,c.manual,c.expires_at,c.issuer,coalesce(s.last_seen,0),coalesce(s.idle_until,0),coalesce(e.code,''),coalesce(e.at,0),coalesce(s.channel,''),coalesce(s.detached_at,0),coalesce(s.link,''),coalesce(s.delivery,''),coalesce(s.delivery_at,0),
 coalesce(s.agent_diagnostics,0),coalesce(s.agent_metrics,0),coalesce(s.node_agent,0),coalesce((SELECT a.last_seen FROM device_sessions a WHERE a.device_id=d.id AND a.key_version=d.key_version AND a.node_agent=1 ORDER BY a.generation DESC LIMIT 1),0)
 FROM device_identities d JOIN device_keys k ON k.device_id=d.id AND k.version=d.key_version
 JOIN device_codes c ON c.device_id=d.id AND c.key_version=d.key_version
 LEFT JOIN device_last_denials e ON e.device_id=d.id AND e.key_version=d.key_version
 LEFT JOIN device_sessions s ON s.device_id=d.id AND s.generation=d.generation AND s.ended_at IS NULL
 WHERE d.space_id=? AND (?='' OR d.node_id=?)`

func scan(row interface{ Scan(...any) error }, now int64) (record, error) {
	var v record
	err := row.Scan(&v.space, &v.node, &v.typeID, &v.ID, &v.Revision, &v.State, &v.KeyVersion, &v.Generation, &v.Reason,
		&v.public, &v.capability, &v.Manual, &v.ExpiresAt, &v.issuer, &v.LastSeen, &v.IdleUntil, &v.LastDenial, &v.DeniedAt, &v.Channel, &v.DetachedAt, &v.link, &v.Delivery, &v.DeliveryAt, &v.AgentDiagnostics, &v.AgentMetrics, &v.NodeAgent, &v.AgentLastSeen)
	if err != nil {
		return record{}, err
	}
	v.KeyHint = hint(v.public)
	v.Online = v.State == "active" && v.IdleUntil > now && v.DetachedAt == 0
	if v.State != "pending" && v.State != "invited" {
		v.ExpiresAt = 0
	}
	return v, nil
}

// Generation returns the durable session generation for an already authorized
// node. It does not require a live transport or expose registration details.
func Generation(ctx context.Context, tx *sql.Tx, space string, n api.Node) (int64, error) {
	var generation int64
	err := tx.QueryRowContext(ctx, `SELECT generation FROM device_identities
 WHERE space_id=? AND node_id=? AND type_id=?`, space, n.ID, n.TypeID).Scan(&generation)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return generation, err
}

func load(ctx context.Context, tx *sql.Tx, space string, n api.Node, now int64) (record, error) {
	v, err := scan(store.Repeated(tx).QueryRowContext(ctx, projection, space, n.ID, n.ID), now)
	if errors.Is(err, sql.ErrNoRows) {
		return record{Device: api.Device{Node: n, State: "new"}, space: space, node: n.ID, typeID: n.TypeID}, nil
	}
	if err != nil {
		return record{}, err
	}
	if v.typeID != n.TypeID {
		return record{}, access.ErrDenied
	}
	v.Node = n
	return v, nil
}

func (s *Service) List(ctx context.Context) ([]api.Device, error) {
	out := []api.Device{}
	err := s.LocalRead(ctx, "identity.list", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := s.ScopeFilter(ctx, tx, "identity.read")
		if err != nil {
			return err
		}
		all, err := s.Inventory(ctx, tx, a.Space)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, projection, a.Space, "", "")
		if err != nil {
			return err
		}
		defer rows.Close()
		now := s.Bus.Now().UnixMilli()
		devices := map[string]api.Device{}
		for rows.Next() {
			v, err := scan(rows, now)
			if err != nil {
				return err
			}
			devices[v.node] = v.Device
		}
		if err := rows.Err(); err != nil {
			return err
		}
		ready := map[string]bool{}
		for _, n := range all {
			if !allow(nodes.Scope(n)) {
				continue
			}
			v, ok := devices[n.ID]
			if !ok {
				v.State = "new"
			}
			v.Node = n
			if v.Channel != "" {
				if _, ok := ready[v.Channel]; !ok {
					err := s.Bus.Require(ctx, tx, v.Channel)
					if err != nil && !errors.Is(err, work.ErrUnavailable) {
						return err
					}
					ready[v.Channel] = err == nil
				}
				v.ChannelReady = ready[v.Channel]
			}
			// A timed-out session may remain in storage until another
			// challenge. Never advertise its opt-ins as current capabilities.
			if !v.Online || !v.ChannelReady {
				v.NodeAgent, v.AgentMetrics, v.AgentDiagnostics = false, false, false
			}
			out = append(out, v)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
