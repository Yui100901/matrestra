package app

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions/gateway"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const GatewayKeyPurpose = "actions/gateways/v1"
const manageGateways = "actions.gateways"

func (s *Service) BindGatewayKey(key []byte) error {
	if len(key) != 32 {
		return access.ErrInvalid
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	s.gatewayBox, err = cipher.NewGCMWithRandomNonce(block)
	return err
}

func gatewayAD(space, id string) []byte {
	return []byte(GatewayKeyPurpose + "\x00" + space + "\x00" + id)
}

func (s *Service) readTrust(ctx context.Context, tx *sql.Tx, space, id string) (gateway.Credentials, error) {
	var raw []byte
	var data gateway.Credentials
	err := tx.QueryRowContext(ctx, `SELECT sealed FROM action_gateway_trusts WHERE space_id=? AND id=?`, space, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) || s.gatewayBox == nil {
		return data, access.ErrDenied
	}
	if err != nil {
		return data, err
	}
	content, err := s.gatewayBox.Open(nil, nil, raw, gatewayAD(space, id))
	if err != nil {
		return data, access.ErrConflict
	}
	defer clear(content)
	if err = json.Unmarshal(content, &data); err != nil {
		return data, access.ErrConflict
	}
	return data, nil
}

// Routes are resolved in the same transaction as the action intent. Decrypt
// only for the worker that is about to dial a checked, pinned destination.
func (s *Service) route(ctx context.Context, tx *sql.Tx, space string, e api.NodeEndpoint, connect bool) (Gateway, int64, error) {
	addr, ok := gateway.Endpoint(e)
	if !ok {
		return nil, 0, ErrRoute
	}
	var source, id string
	var rev, until int64
	err := tx.QueryRowContext(ctx, `SELECT g.revision,g.source,g.trust_id,COALESCE(t.client_until,0)
 FROM action_gateways g LEFT JOIN action_gateway_trusts t ON g.space_id=t.space_id AND g.trust_id=t.id
 WHERE g.space_id=? AND g.address=?`, space, addr).Scan(&rev, &source, &id, &until)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, 0, err
	}
	if source == "preset" || errors.Is(err, sql.ErrNoRows) {
		if s.Gateway == nil || !s.Gateway.Allowed(e) {
			return nil, 0, ErrRoute
		}
		return s.Gateway, rev, nil
	}
	if source != "console" || until <= s.Bus.Now().UnixMilli() {
		return nil, 0, ErrRoute
	}
	if !connect {
		return nil, rev, nil
	}
	data, err := s.readTrust(ctx, tx, space, id)
	if err != nil {
		return nil, 0, err
	}
	g, _, failure := gateway.Configure(addr, data, s.Bus.Now())
	if failure != "" || !g.Allowed(e) {
		return nil, 0, ErrRoute
	}
	return g, rev, nil
}

func (s *Service) Gateways(ctx context.Context) (api.GatewayPage, error) {
	out := api.GatewayPage{Items: []api.ActionGateway{}, Trusts: []api.GatewayTrust{}}
	err := s.Run(ctx, "actions.gateway.list", manageGateways, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		return s.listGateways(ctx, tx, a.Space, &out)
	})
	if err != nil {
		return api.GatewayPage{}, err
	}
	return out, nil
}

func (s *Service) listGateways(ctx context.Context, tx *sql.Tx, space string, out *api.GatewayPage) error {
	all := map[string]api.ActionGateway{}
	for _, v := range gateway.Presets(s.Gateway) {
		all[v.Address] = v
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,name,fingerprint,client_until,ca_until FROM action_gateway_trusts WHERE space_id=? ORDER BY name,id`, space)
	if err != nil {
		return err
	}
	defer rows.Close()
	trusts := map[string]api.GatewayTrust{}
	for rows.Next() {
		var v api.GatewayTrust
		if err = rows.Scan(&v.ID, &v.Name, &v.Fingerprint, &v.ClientUntil, &v.CAUntil); err != nil {
			return err
		}
		trusts[v.ID] = v
		out.Trusts = append(out.Trusts, v)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	rows, err = tx.QueryContext(ctx, `SELECT address,source,revision,trust_id,updated_at FROM action_gateways WHERE space_id=?`, space)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		v := api.ActionGateway{Protocol: "https"}
		if err = rows.Scan(&v.Address, &v.Source, &v.Revision, &v.TrustID, &v.UpdatedAt); err != nil {
			return err
		}
		preset, ok := all[v.Address]
		v.Preset = ok
		switch v.Source {
		case "preset":
			v.Enabled, v.CAUntil, v.ClientUntil = ok, preset.CAUntil, preset.ClientUntil
		case "console":
			trust, present := trusts[v.TrustID]
			v.Enabled, v.CAUntil, v.ClientUntil = present, trust.CAUntil, trust.ClientUntil
		}
		all[v.Address] = v
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, v := range all {
		out.Items = append(out.Items, v)
	}
	slices.SortFunc(out.Items, func(a, b api.ActionGateway) int { return strings.Compare(a.Address, b.Address) })
	return nil
}

// GatewayReadiness is limited to installation diagnostics in the authorized
// space. Combine overrides and presets by endpoint without opening any key.
func (s *Service) GatewayReadiness(ctx context.Context, tx *sql.Tx, space string) (int, bool, error) {
	var page api.GatewayPage
	if err := s.listGateways(ctx, tx, space, &page); err != nil {
		return 0, false, err
	}
	now := s.Bus.Now()
	_, presetValid := gateway.Readiness(s.Gateway, now)
	total, valid := 0, true
	for _, v := range page.Items {
		if !v.Enabled {
			continue
		}
		total++
		switch v.Source {
		case "preset":
			valid = valid && presetValid
		case "console":
			valid = valid && v.ClientUntil > now.UnixMilli() && v.CAUntil > now.UnixMilli()
		default:
			valid = false
		}
	}
	return total, total > 0 && valid, nil
}

type gatewayCandidate struct {
	state     api.ActionGateway
	transport Gateway
	trust     api.GatewayTrust
	upload    *gateway.Credentials
}

func gatewayRevision(ctx context.Context, tx *sql.Tx, space, addr string, want int64) error {
	var rev int64
	err := tx.QueryRowContext(ctx, `SELECT revision FROM action_gateways WHERE space_id=? AND address=?`, space, addr).Scan(&rev)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if rev != want {
		return access.ErrConflict
	}
	return nil
}

func (s *Service) candidate(ctx context.Context, tx *sql.Tx, a access.Subject, in api.GatewayChange, c *gatewayCandidate) (string, error) {
	addr, ok := gateway.Address(in.Address)
	if !ok || in.Protocol != "https" || in.Revision < 0 {
		return "", access.ErrInvalid
	}
	v := api.ActionGateway{Address: addr.String(), Protocol: "https", Revision: in.Revision, TrustID: in.TrustID, Source: "console", Enabled: true}
	if err := gatewayRevision(ctx, tx, a.Space, v.Address, v.Revision); err != nil {
		return "", err
	}
	for _, p := range gateway.Presets(s.Gateway) {
		if p.Address == v.Address {
			v.Preset = true
			if in.Action == "preset" {
				v.CAUntil, v.ClientUntil = p.CAUntil, p.ClientUntil
			}
			break
		}
	}
	c.state = v
	upload := in.CA != "" || in.Certificate != "" || in.PrivateKey != "" || in.Name != ""
	switch in.Action {
	case "revoke":
		if upload || in.TrustID != "" || (!v.Preset && v.Revision == 0) {
			return "", access.ErrInvalid
		}
		c.state.Source, c.state.Enabled = "revoked", false
		return "", nil
	case "preset":
		if upload || in.TrustID != "" || !v.Preset {
			return "", access.ErrInvalid
		}
		c.transport, c.state.Source = s.Gateway, "preset"
		return "", nil
	case "save":
		var data gateway.Credentials
		if in.TrustID != "" {
			if upload {
				return "", access.ErrInvalid
			}
			var err error
			data, err = s.readTrust(ctx, tx, a.Space, in.TrustID)
			if err != nil {
				return "", err
			}
		} else {
			if strings.TrimSpace(in.Name) == "" || len(in.Name) > 160 || strings.ContainsAny(in.Name, "\r\n\x00") {
				return "", access.ErrInvalid
			}
			data = gateway.Credentials{CA: in.CA, Certificate: in.Certificate, PrivateKey: in.PrivateKey}
			c.upload = &data
		}
		var failure string
		c.transport, c.trust, failure = gateway.Configure(v.Address, data, s.Bus.Now())
		c.trust.Name = strings.TrimSpace(in.Name)
		c.state.CAUntil, c.state.ClientUntil = c.trust.CAUntil, c.trust.ClientUntil
		return failure, nil
	}
	return "", access.ErrInvalid
}

func (s *Service) GatewayCheck(ctx context.Context, in api.GatewayChange) (api.GatewayResult, error) {
	if in.Action != "save" && in.Action != "preset" {
		return api.GatewayResult{}, access.ErrInvalid
	}
	return s.gatewayChange(ctx, in, false)
}
func (s *Service) GatewayApply(ctx context.Context, in api.GatewayChange) (api.GatewayResult, error) {
	if in.Action == "forget" {
		err := s.Run(ctx, "actions.gateway.forget", manageGateways, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
			if in.TrustID == "" {
				return access.ErrInvalid
			}
			result, err := tx.ExecContext(ctx, `DELETE FROM action_gateway_trusts WHERE space_id=? AND id=? AND NOT EXISTS
    (SELECT 1 FROM action_gateways WHERE space_id=? AND trust_id=?)`, a.Space, in.TrustID, a.Space, in.TrustID)
			if err != nil {
				return err
			}
			if n, err := result.RowsAffected(); err != nil || n != 1 {
				return access.ErrConflict
			}
			return s.Audit(ctx, tx, a, "actions.gateway.forget", in.TrustID)
		})
		return api.GatewayResult{}, err
	}
	return s.gatewayChange(ctx, in, true)
}

// Never hold a database writer lock over a network probe. Revalidate the
// same principal, route revision and immutable reference before publishing.
func (s *Service) gatewayChange(ctx context.Context, in api.GatewayChange, apply bool) (api.GatewayResult, error) {
	var out api.GatewayResult
	var owner access.Subject
	var c gatewayCandidate
	err := s.Run(ctx, "actions.gateway.prepare", manageGateways, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		owner = a
		var err error
		out.Failure, err = s.candidate(ctx, tx, a, in, &c)
		return err
	})
	if err != nil {
		return api.GatewayResult{}, err
	}
	v := &c.state
	if out.Failure == "" && v.Enabled {
		out.PeerUntil, out.Failure = gateway.Probe(ctx, c.transport, v.Address)
	}
	err = s.Run(ctx, "actions.gateway.commit", manageGateways, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if a != owner {
			return access.ErrDenied
		}
		if err := gatewayRevision(ctx, tx, a.Space, v.Address, v.Revision); err != nil {
			return err
		}
		if v.TrustID != "" {
			if _, err := s.readTrust(ctx, tx, a.Space, v.TrustID); err != nil {
				return err
			}
		}
		if v.Enabled && out.Failure == "" && v.ClientUntil <= s.Bus.Now().UnixMilli() {
			out.Failure = "expired"
		}
		if out.Failure != "" {
			return s.Bus.Audit(ctx, tx, a.Trace(v.Address), "actions.gateway.check", "failed")
		}
		if !apply {
			return s.Audit(ctx, tx, a, "actions.gateway.check", v.Address)
		}
		if c.upload != nil {
			if s.gatewayBox == nil {
				return access.ErrDenied
			}
			v.TrustID = rand.Text()
			content, err := json.Marshal(c.upload)
			if err != nil {
				return err
			}
			defer clear(content)
			sealed := s.gatewayBox.Seal(nil, nil, content, gatewayAD(a.Space, v.TrustID))
			if _, err = tx.ExecContext(ctx, `INSERT INTO action_gateway_trusts(space_id,id,name,fingerprint,client_until,ca_until,sealed) VALUES(?,?,?,?,?,?,?)`,
				a.Space, v.TrustID, c.trust.Name, c.trust.Fingerprint, v.ClientUntil, v.CAUntil, sealed); err != nil {
				return err
			}
		}
		v.Revision++
		v.UpdatedAt = s.Bus.Now().UnixMilli()
		if _, err := tx.ExecContext(ctx, `INSERT INTO action_gateways(space_id,address,revision,source,trust_id,updated_at) VALUES(?,?,?,?,?,?)
   ON CONFLICT(space_id,address) DO UPDATE SET revision=excluded.revision,source=excluded.source,trust_id=excluded.trust_id,updated_at=excluded.updated_at`,
			a.Space, v.Address, v.Revision, v.Source, v.TrustID, v.UpdatedAt); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "actions.gateway."+in.Action, v.Address)
	})
	if err != nil {
		return api.GatewayResult{}, err
	}
	out.Gateway = *v
	return out, nil
}
