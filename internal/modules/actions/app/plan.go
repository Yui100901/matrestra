// Package app owns device action admission, delivery and reconciliation.
package app

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions/contract"
	identity "github.com/Yui100901/matrestra/internal/modules/identity/contract"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/device"
)

var (
	ErrReconcile = fmt.Errorf("prior operation requires reconciliation: %w", access.ErrConflict)
	ErrOffline   = errors.New("device offline")
	ErrLicense   = errors.New("action grant unavailable")
	ErrRoute     = errors.New("route unavailable")
)

type Service struct {
	Reading func(context.Context, *sql.Tx, string, string, string) (*api.Reading, error)
	access.Runtime
	Inventory  func(context.Context, *sql.Tx, string) ([]api.Node, error)
	Resolve    func(context.Context, *sql.Tx, string, string) (api.NodeDetail, error)
	Identity   func(context.Context, *sql.Tx, string, string) (identity.Record, error)
	Values     func([]api.FieldSpec, []byte) bool
	License    func(context.Context, *sql.Tx, identity.Subject, string) (string, error)
	Gateway    Gateway
	gatewayBox cipher.AEAD
	// Optional trusted providers recheck their own authorization at send time.
	CheckReservation func(context.Context, *sql.Tx, string, string, contract.Origin) error
	CheckOrigin      func(context.Context, *sql.Tx, contract.Dispatch) error
}

func decision(err error) string {
	switch {
	case errors.Is(err, ErrOffline):
		return "offline"
	case errors.Is(err, ErrRoute):
		return "route"
	case errors.Is(err, ErrLicense):
		return "license"
	case errors.Is(err, access.ErrDenied):
		return "denied"
	case errors.Is(err, access.ErrInvalid):
		return "invalid"
	case errors.Is(err, access.ErrConflict):
		return "changed"
	case errors.Is(err, work.ErrUnavailable):
		return "disabled"
	}
	return ""
}

func public(err error) error {
	switch {
	case errors.Is(err, ErrOffline), errors.Is(err, ErrRoute):
		return access.ErrConflict
	case errors.Is(err, ErrLicense):
		return access.ErrDenied
	}
	return err
}

func findAction(schema api.NodeSchema, key string) (api.ActionSpec, bool) {
	for _, spec := range schema.Actions {
		if spec.Key == key {
			return spec, true
		}
	}
	return api.ActionSpec{}, false
}

func authorize(tx *sql.Tx, grants access.GrantLookup, n api.Node, risk string) (string, error) {
	sc := nodes.Scope(n)
	checks := []access.ObjectCheck{{Point: "actions.read", Target: sc}, {Point: "actions.run", Target: sc}}
	if risk == "high" {
		checks = append(checks, access.ObjectCheck{Point: "actions.high", Target: sc})
	}
	return grants(tx, checks...)
}

func (s *Service) plan(ctx context.Context, tx *sql.Tx, a access.Subject, in api.ActionIntent) (contract.Plan, error) {
	var p contract.Plan
	if err := s.Bus.Require(ctx, tx, "actions"); err != nil {
		return p, err
	}
	n, err := s.Resolve(ctx, tx, a.Space, in.NodeID)
	if err != nil {
		return p, err
	}
	grants, err := s.GrantLookup(ctx, tx, a)
	if err != nil {
		return p, err
	}
	return s.prepare(ctx, tx, a, grants, n, in)
}

// PreflightActions resolves the actor once for this inventory transaction.
// Admission and extraction still resolve all facts again before each effect.
func (s *Service) PreflightActions(ctx context.Context, tx *sql.Tx, a access.Subject) (func(api.NodeDetail, api.ActionIntent) (contract.Plan, string, error), error) {
	if err := s.Bus.Require(ctx, tx, "actions"); err != nil {
		return nil, err
	}
	grants, err := s.GrantLookup(ctx, tx, a)
	if err != nil {
		return nil, err
	}
	return func(n api.NodeDetail, in api.ActionIntent) (contract.Plan, string, error) {
		p, err := s.prepare(ctx, tx, a, grants, n, in)
		if why := decision(err); why != "" {
			return contract.Plan{}, why, nil
		}
		return p, "", err
	}, nil
}

func (s *Service) prepare(ctx context.Context, tx *sql.Tx, a access.Subject, grants access.GrantLookup, n api.NodeDetail, in api.ActionIntent) (contract.Plan, error) {
	var p contract.Plan
	if n.ID != in.NodeID {
		return p, access.ErrDenied
	}
	spec, ok := findAction(n.Schema, in.Action)
	stamp, err := authorize(tx, grants, n.Node, spec.Risk)
	if err != nil {
		return p, err
	}
	if n.Revision != in.NodeRevision || n.Version != in.Capability || n.Retired {
		return p, access.ErrConflict
	}
	data := []byte(in.InputsJSON)
	if !ok || in.TimeoutSeconds < 1 || in.TimeoutSeconds > 3600 || !device.ActionValues(data) || !s.Values(spec.Inputs, data) {
		return p, access.ErrInvalid
	}
	if spec.Confirm != "" {
		var values map[string]json.RawMessage
		if err := device.Decode(data, &values); err != nil {
			return p, access.ErrInvalid
		}
		p.Expected = string(values[spec.Confirm])
		var valid bool
		for _, f := range n.Schema.Properties {
			if f.Key == spec.Confirm {
				f.Required = true
				single, _ := json.Marshal(map[string]json.RawMessage{f.Key: values[f.Key]})
				valid = s.Values([]api.FieldSpec{f}, single)
			}
		}
		if !valid {
			return p, access.ErrInvalid
		}
	}
	d, err := s.Identity(ctx, tx, a.Space, n.ID)
	if errors.Is(err, access.ErrDenied) {
		return p, ErrOffline
	}
	if err != nil {
		return p, err
	}
	if d.Space != a.Space || d.NodeID != n.ID || d.TypeID != n.TypeID || d.Capability != n.Version || d.State != "active" ||
		d.SessionID == "" || d.IdleUntil <= s.Bus.Now().UnixMilli() {
		return p, ErrOffline
	}
	p.View = api.ActionPreview{Intent: in, NodeName: n.Name, Generation: d.Generation, Risk: spec.Risk, Licensed: spec.Access == "licensed", Confirm: spec.Confirm, Channel: d.Channel, Route: "pull"}
	if err := s.Bus.Require(ctx, tx, p.View.Channel); err != nil {
		return p, err
	}
	if in.EndpointID != "" {
		if d.Channel != "https" {
			return p, ErrRoute
		}
		for _, e := range n.Endpoints {
			if e.ID == in.EndpointID && e.Transport == "https" && slices.Contains(e.Capabilities, "action."+spec.Key) {
				p.View.Route = e.Label
				p.Endpoint = &e
				break
			}
		}
		if p.Endpoint == nil {
			return p, ErrRoute
		}
		_, p.GatewayRevision, err = s.route(ctx, tx, a.Space, *p.Endpoint, false)
		if err != nil {
			return p, err
		}
	}
	if p.View.Licensed {
		if s.License == nil {
			return p, ErrLicense
		}
		p.License, err = s.License(ctx, tx, d.Subject, "action."+spec.Key)
		if err != nil {
			return p, err
		}
		if p.License == "" {
			return p, ErrLicense
		}
	}
	p.Actor, p.Stamp, p.DeviceID, p.TypeID, p.KeyVersion, p.Spec = a, stamp, d.DeviceID, n.TypeID, d.KeyVersion, spec
	return p, nil
}

// Inspect returns an exclusion reason only for expected policy outcomes.
// I/O and storage failures must abort the whole caller transaction.
func (s *Service) Inspect(ctx context.Context, tx *sql.Tx, a access.Subject, in api.ActionIntent) (contract.Plan, string, error) {
	p, err := s.plan(ctx, tx, a, in)
	if reason := decision(err); reason != "" {
		return contract.Plan{}, reason, nil
	}
	return p, "", err
}

func (s *Service) recheck(ctx context.Context, tx *sql.Tx, p contract.Plan) error {
	live, err := s.plan(ctx, tx, p.Actor, p.View.Intent)
	if err != nil {
		return err
	}
	live.NotAfter = p.NotAfter
	live.View.ID, live.View.ExpiresAt = p.View.ID, p.View.ExpiresAt
	if !reflect.DeepEqual(live, p) {
		return access.ErrConflict
	}
	return nil
}

// Check only after resolving the node and the viewer's grants. Include a
// delivered action whose deadline passed before the expiry worker ran.
// Reading this flag never advances a delivery or treats evidence as a finding.
func (s *Service) checkPending(ctx context.Context, tx *sql.Tx, space, node string) error {
	var pending bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM action_targets
 WHERE space_id=? AND node_id=? AND finding='' AND
 (state='unknown' OR (state IN ('sent','received') AND deadline<=?)))`, space, node, s.Bus.Now().UnixMilli()).Scan(&pending)
	if err != nil {
		return err
	}
	if pending {
		return ErrReconcile
	}
	return nil
}

func (s *Service) Preview(ctx context.Context, in api.ActionIntent) (api.ActionPreview, error) {
	var out api.ActionPreview
	err := s.Run(ctx, "actions.preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		p, err := s.plan(ctx, tx, a, in)
		if err != nil {
			return public(err)
		}
		if err = s.checkPending(ctx, tx, a.Space, in.NodeID); err != nil {
			return err
		}
		now := s.Bus.Now()
		p.View.ID, p.View.ExpiresAt = rand.Text(), now.Add(3*time.Minute).UnixMilli()
		out = p.View
		raw, err := json.Marshal(p)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM action_previews WHERE id IN (SELECT id FROM action_previews WHERE expires_at<=? LIMIT 64)", now.UnixMilli()); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO action_previews(id,space_id,member_id,expires_at,plan) VALUES(?,?,?,?,?)", out.ID, a.Space, a.Member, out.ExpiresAt, raw)
		return err
	})
	if err != nil {
		return api.ActionPreview{}, err
	}
	return out, nil
}

func (s *Service) preview(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (contract.Plan, error) {
	var p contract.Plan
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT plan FROM action_previews WHERE space_id=? AND member_id=? AND id=? AND expires_at>?", a.Space, a.Member, id, s.Bus.Now().UnixMilli()).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return p, access.ErrConflict
	}
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal(raw, &p); err != nil {
		return p, err
	}
	if p.Actor != a || p.View.ID != id {
		return p, access.ErrDenied
	}
	if err = s.recheck(ctx, tx, p); err != nil {
		return p, public(err)
	}
	return p, s.checkPending(ctx, tx, a.Space, p.View.Intent.NodeID)
}

func (s *Service) Review(ctx context.Context, in api.ActionReview) (api.Ticket, error) {
	inspect := func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		p, err := s.preview(ctx, tx, a, in.PreviewID)
		if err != nil {
			return nil, err
		}
		if p.View.Risk != "high" {
			return nil, access.ErrInvalid
		}
		return p, nil
	}
	// A stale connection, a missing grant or a normal action must fail
	// before attempting a password or consuming a second factor.
	if err := s.Run(ctx, "actions.precheck", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		_, err := inspect(ctx, tx, a)
		return err
	}); err != nil {
		return api.Ticket{}, err
	}
	return s.Confirm(ctx, in.Proof, "actions.high", "", inspect)
}

func (s *Service) Nodes(ctx context.Context) ([]api.ActionNode, error) {
	out := []api.ActionNode{}
	err := s.Run(ctx, "actions.list", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allowed, err := s.ScopeFilter(ctx, tx, "actions.read")
		if err != nil {
			return err
		}
		list, err := s.Inventory(ctx, tx, a.Space)
		if err != nil {
			return err
		}
		for _, node := range list {
			if node.Retired || !allowed(nodes.Scope(node)) {
				continue
			}
			n, err := s.Resolve(ctx, tx, a.Space, node.ID)
			if err != nil {
				return err
			}
			d, err := s.Identity(ctx, tx, a.Space, node.ID)
			if err != nil && !errors.Is(err, access.ErrDenied) {
				return err
			}
			item := api.ActionNode{Node: node, Actions: n.Schema.Actions, Routes: []api.ActionRoute{}, Channel: d.Channel, Generation: d.Generation,
				Online: d.State == "active" && d.Capability == node.Version && d.TypeID == node.TypeID && d.SessionID != "" && d.IdleUntil > s.Bus.Now().UnixMilli()}
			if item.Online {
				if err := s.Bus.Require(ctx, tx, d.Channel); errors.Is(err, work.ErrUnavailable) {
					item.Online = false
				} else if err != nil {
					return err
				}
			}
			for _, e := range n.Endpoints {
				if d.Channel != "https" || e.Transport != "https" {
					continue
				}
				if _, _, err = s.route(ctx, tx, a.Space, e, false); errors.Is(err, ErrRoute) {
					continue
				} else if err != nil {
					return err
				}
				route := api.ActionRoute{ID: e.ID, Label: e.Label, Actions: []string{}}
				for _, cap := range e.Capabilities {
					if key, ok := strings.CutPrefix(cap, "action."); ok {
						route.Actions = append(route.Actions, key)
					}
				}
				if len(route.Actions) > 0 {
					item.Routes = append(item.Routes, route)
				}
			}
			out = append(out, item)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
