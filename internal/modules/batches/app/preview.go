package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/protocol/device"
)

func (s *Service) build(ctx context.Context, tx *sql.Tx, a access.Subject, in api.BatchIntent, prior string) (run, error) {
	var r run
	if in.SnapshotID == "" || in.Action == "" || len(in.Action) > 128 || in.TimeoutSeconds < 1 || in.TimeoutSeconds > 3600 ||
		in.BatchSize < 1 || in.BatchSize > 500 || in.FailureLimit < 1 || in.FailureLimit > 500 || len(in.Routes) > 500 || !device.ActionValues([]byte(in.InputsJSON)) {
		return r, access.ErrInvalid
	}
	stamp, err := s.stamp(ctx, tx, a)
	if err != nil {
		return r, err
	}
	frozen, authorize, err := s.Groups.PreflightTargets(ctx, tx, a, in.SnapshotID)
	if err != nil {
		return r, err
	}
	inspect, err := s.Actions.PreflightActions(ctx, tx, a)
	if err != nil {
		return r, err
	}
	g := frozen.Group
	retry := map[string]string{}
	if prior != "" {
		original, err := s.load(ctx, tx, a.Space, prior)
		if err != nil {
			return r, err
		}
		if original.Header.Actor != a || original.Header.Summary.State != "finished" || !reflect.DeepEqual(original.Header.Intent, in) {
			return r, access.ErrConflict
		}
		if err = s.canRead(ctx, tx, &original); err != nil {
			return r, err
		}
		for i := range original.Entries {
			e := &original.Entries[i]
			if err := s.retry(ctx, tx, &original.Header, e); err != nil {
				return r, err
			}
			if e.Item.Retryable {
				retry[e.Item.NodeID] = e.Item.OperationID
			}
		}
		if len(retry) == 0 {
			return r, access.ErrConflict
		}
	}
	routes := map[string]string{}
	for _, route := range in.Routes {
		if route.NodeID == "" || route.EndpointID == "" || routes[route.NodeID] != "" {
			return r, access.ErrInvalid
		}
		routes[route.NodeID] = route.EndpointID
	}
	r.Header = header{Actor: a, Stamp: stamp, Intent: in, Summary: api.BatchSummary{FrozenAt: frozen.CreatedAt, ApprovedAt: frozen.ApprovedAt, State: "preview", GroupID: g.ID, GroupName: g.Name, GroupRevision: g.Revision, SnapshotID: frozen.ID, Owner: a.Member, Action: in.Action, RetryOf: prior}}
	var eligible int64
	for _, m := range g.Members {
		endpoint := routes[m.ID]
		delete(routes, m.ID)
		if prior != "" && retry[m.ID] == "" {
			continue
		}
		n, err := s.Resolve(ctx, tx, a.Space, m.ID)
		if err != nil {
			return r, err
		}
		e := entry{Item: api.BatchItem{NodeID: m.ID, NodeName: n.Name, Kind: n.Kind, SceneRole: m.SceneRole, NodeRevision: m.Revision, Capability: n.Version, State: "waiting", RetryOf: retry[m.ID]}}
		e.Authority, err = authorize(n.Node)
		if err != nil {
			return r, err
		}
		intent := api.ActionIntent{NodeID: m.ID, NodeRevision: m.Revision, Capability: n.Version, Action: in.Action, EndpointID: endpoint, InputsJSON: in.InputsJSON, TimeoutSeconds: in.TimeoutSeconds}
		p, why, err := inspect(n, intent)
		if err != nil {
			return r, err
		}
		if why == "" {
			free, err := s.Actions.Available(ctx, tx, a.Space, m.ID)
			if err != nil {
				return r, err
			}
			if !free {
				why = "busy"
			}
		}
		if why != "" {
			e.Item.State, e.Item.Reason = "skipped", why
		} else {
			e.Item.Channel, e.Item.Generation, e.Item.Route = p.View.Channel, p.View.Generation, p.View.Route
			e.Item.Risk, e.Item.Licensed, e.Item.RetrySafe = p.View.Risk, p.View.Licensed, p.Spec.RetrySafe
			if prior != "" && (!p.Spec.RetrySafe || p.Spec.Risk != "normal") {
				return r, access.ErrConflict
			}
			e.Item.Wave = eligible/in.BatchSize + 1
			eligible++
			r.Header.Summary.Waves = e.Item.Wave
			e.Plan = &p
		}
		r.Entries = append(r.Entries, e)
	}
	if len(routes) > 0 || len(r.Entries) == 0 || prior != "" && len(r.Entries) != len(retry) {
		return r, access.ErrInvalid
	}
	return r, nil
}

func (s *Service) preview(ctx context.Context, in api.BatchIntent, prior string) (api.Batch, error) {
	var out api.Batch
	err := s.Run(ctx, "batches.preview", "batches.run", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if prior != "" {
			h, err := loadHeader(ctx, tx, a.Space, prior)
			if err != nil {
				return err
			}
			if h.Actor != a {
				return access.ErrDenied
			}
			in = h.Intent
		}
		r, err := s.build(ctx, tx, a, in, prior)
		if err != nil {
			return err
		}
		out = r.view()
		now := s.Bus.Now()
		out.Summary.ID, out.ExpiresAt = rand.Text(), now.Add(3*time.Minute).UnixMilli()
		data, err := json.Marshal(r)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM batch_previews WHERE id IN (SELECT id FROM batch_previews WHERE expires_at<=? LIMIT 32)", now.UnixMilli()); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO batch_previews(id,space_id,member_id,expires_at,plan) VALUES(?,?,?,?,?)", out.Summary.ID, a.Space, a.Member, out.ExpiresAt, data)
		return err
	})
	if err != nil {
		return api.Batch{}, err
	}
	return out, nil
}
func (s *Service) Preview(ctx context.Context, in api.BatchIntent) (api.Batch, error) {
	return s.preview(ctx, in, "")
}
func (s *Service) Retry(ctx context.Context, in api.BatchRef) (api.Batch, error) {
	if in.ID == "" {
		return api.Batch{}, access.ErrInvalid
	}
	return s.preview(ctx, api.BatchIntent{}, in.ID)
}

func exclusions(r run) []string {
	var out []string
	for _, e := range r.Entries {
		if e.Plan == nil {
			out = append(out, e.Item.NodeID)
		}
	}
	return out
}
func (s *Service) review(ctx context.Context, tx *sql.Tx, a access.Subject, in api.BatchChoice) (run, error) {
	var r run
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT plan FROM batch_previews WHERE id=? AND space_id=? AND member_id=? AND expires_at>?", in.PreviewID, a.Space, a.Member, s.Bus.Now().UnixMilli()).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return r, access.ErrConflict
	}
	if err != nil {
		return r, err
	}
	if err = json.Unmarshal(raw, &r); err != nil {
		return r, err
	}
	if r.Header.Actor != a {
		return r, access.ErrDenied
	}
	if r.Header.Summary.Waves == 0 || !slices.Equal(exclusions(r), in.Exclude) {
		return r, access.ErrConflict
	}
	live, err := s.build(ctx, tx, a, r.Header.Intent, r.Header.Summary.RetryOf)
	if err != nil {
		return r, err
	}
	if !reflect.DeepEqual(r, live) {
		return r, access.ErrConflict
	}
	return r, nil
}

// Use only the executable, server-resolved plans. Excluded targets can
// neither raise the risk of a safe retry nor hide a high-risk action.
func (r *run) requiresProof() bool {
	for _, e := range r.Entries {
		if e.Plan != nil && e.Plan.Spec.Risk != "normal" {
			return true
		}
	}
	return false
}

type acceptance struct {
	Choice api.BatchChoice
	Plan   run
}

func (s *Service) Review(ctx context.Context, in api.BatchReview) (api.Ticket, error) {
	var high bool
	if err := s.Run(ctx, "batches.precheck", "batches.run", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		r, err := s.review(ctx, tx, a, in.Choice)
		high = r.requiresProof()
		return err
	}); err != nil {
		return api.Ticket{}, err
	}
	inspect := func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		r, err := s.review(ctx, tx, a, in.Choice)
		if err != nil {
			return nil, err
		}
		if high != r.requiresProof() {
			return nil, access.ErrConflict
		}
		return acceptance{in.Choice, r}, nil
	}
	if high {
		return s.Confirm(ctx, in.Proof, "batches.apply", "batches.run", inspect)
	}
	return s.Acknowledge(ctx, "batches.apply", "batches.run", inspect)
}
