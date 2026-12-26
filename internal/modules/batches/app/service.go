// Package app coordinates durable waves of independently authorized actions.
package app

import (
	"context"
	"database/sql"
	"errors"
	"reflect"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions/contract"
	"github.com/Yui100901/matrestra/internal/modules/batches/domain"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type Actions interface {
	PreflightActions(context.Context, *sql.Tx, access.Subject) (func(api.NodeDetail, api.ActionIntent) (contract.Plan, string, error), error)
	Available(context.Context, *sql.Tx, string, string) (bool, error)
	SubmitReserved(context.Context, *sql.Tx, contract.Plan, contract.Origin, string, string) (api.DeviceAction, error)
	Reconciled(context.Context, *sql.Tx, string, contract.Origin) (int64, error)
	Status(context.Context, *sql.Tx, string, string, contract.Origin) (api.DeviceAction, error)
	Retryable(context.Context, *sql.Tx, string, string, contract.Origin) (bool, error)
	Withdraw(context.Context, *sql.Tx, string, string, contract.Origin) error
}
type Groups interface {
	PreflightTargets(context.Context, *sql.Tx, access.Subject, string) (api.FrozenGroup, func(api.Node) (string, error), error)
	HeldTarget(context.Context, *sql.Tx, access.Subject, string, api.Node) (string, error)
}
type Service struct {
	access.Runtime
	Actions Actions
	Groups  Groups
	Resolve func(context.Context, *sql.Tx, string, string) (api.NodeDetail, error)
}

type header struct {
	Summary      api.BatchSummary
	Intent       api.BatchIntent
	Actor        access.Subject
	Stamp        string
	Acknowledged int64
}
type entry struct {
	Item      api.BatchItem
	Plan      *contract.Plan
	Authority string
	Submitted bool
}
type run struct {
	Header  header
	Entries []entry
}

func (r *run) view() api.Batch {
	v := api.Batch{Summary: r.Header.Summary, Intent: r.Header.Intent, Items: make([]api.BatchItem, len(r.Entries))}
	v.Summary.Reconciled = 0
	for i, e := range r.Entries {
		v.Items[i] = e.Item
		if e.Item.State == "unknown" && e.Item.Finding != "" {
			v.Summary.Reconciled++
		}
	}
	if v.Summary.Parameters == nil {
		var schemas [][]api.FieldSpec
		for _, e := range r.Entries {
			if e.Plan != nil {
				schemas = append(schemas, e.Plan.Spec.Inputs)
			}
		}
		v.Summary.Parameters = parameters(v.Intent.InputsJSON, schemas)
	}
	v.Summary.Counts = domain.Counts(v.Items)
	return v
}
func (h *header) origin() contract.Origin {
	return contract.Origin{Source: "group", Parent: h.Summary.ID}
}
func (h *header) trace(target string) work.Trace {
	t := h.Actor.Trace(target)
	t.Cause = h.Summary.ID
	return t
}

func (s *Service) stamp(ctx context.Context, tx *sql.Tx, a access.Subject) (string, error) {
	if err := s.Bus.Require(ctx, tx, "batches"); err != nil {
		return "", err
	}
	if err := s.BackgroundSpace(ctx, tx, a, "batches.run"); err != nil {
		return "", err
	}
	return s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: "batches.run"}, access.ObjectCheck{Point: "batches.read"})
}

func (s *Service) authorized(ctx context.Context, tx *sql.Tx, h *header) error {
	live, err := s.stamp(ctx, tx, h.Actor)
	if err != nil {
		return err
	}
	if live != h.Stamp {
		return access.ErrDenied
	}
	return nil
}

// Check is called in the same writer as admission and again on extraction.
// Only the reserved target in the released wave may use this parent.
func (s *Service) Check(ctx context.Context, tx *sql.Tx, d contract.Dispatch) error {
	if d.Origin.Source != "group" || d.Origin.Parent == "" {
		return access.ErrDenied
	}
	if err := s.Bus.Require(ctx, tx, "batches"); err != nil {
		return err
	}
	h, err := loadHeader(ctx, tx, d.Plan.Actor.Space, d.Origin.Parent)
	if err != nil {
		return err
	}
	if h.Actor != d.Plan.Actor || h.Summary.State != "running" && h.Summary.State != "draining" {
		return access.ErrDenied
	}
	if err := s.authorized(ctx, tx, &h); err != nil {
		return err
	}
	e, err := target(ctx, tx, h.Summary.ID, d.OperationID)
	if err != nil {
		return err
	}
	if e.Plan == nil || (e.Item.State != "waiting" && e.Item.State != "queued") || e.Item.Wave != h.Summary.CurrentWave || !reflect.DeepEqual(*e.Plan, d.Plan) {
		return access.ErrDenied
	}
	return s.hold(ctx, tx, &h, e)
}

func (s *Service) hold(ctx context.Context, tx *sql.Tx, h *header, e entry) error {
	n, err := s.Resolve(ctx, tx, h.Actor.Space, e.Item.NodeID)
	if err != nil {
		return err
	}
	live, err := s.Groups.HeldTarget(ctx, tx, h.Actor, h.Intent.SnapshotID, n.Node)
	if err != nil {
		return err
	}
	if live != e.Authority {
		return access.ErrDenied
	}
	return nil
}

// Full-group visibility also applies to history. Reading a group never
// reveals an action result outside the reader's current object scope.
func (s *Service) canRead(ctx context.Context, tx *sql.Tx, r *run) error {
	allow, err := s.reader(ctx, tx)
	if err != nil {
		return err
	}
	for _, e := range r.Entries {
		if !allow(e.Item.NodeID, e.Item.Kind, e.Plan != nil) {
			return access.ErrDenied
		}
	}
	return nil
}

func (s *Service) reader(ctx context.Context, tx *sql.Tx) (func(string, string, bool) bool, error) {
	allow, err := s.ScopeFilter(ctx, tx, "nodes.read")
	if err != nil {
		return nil, err
	}
	actions, err := s.ScopeFilter(ctx, tx, "actions.read")
	if err != nil {
		return nil, err
	}
	return func(id, kind string, planned bool) bool {
		sc := nodes.Scope(api.Node{ID: id, Kind: kind})
		return allow(sc) && (!planned || actions(sc))
	}, nil
}

func reason(err error) string {
	switch {
	case errors.Is(err, access.ErrDenied):
		return "denied"
	case errors.Is(err, access.ErrConflict):
		return "changed"
	case errors.Is(err, access.ErrInvalid):
		return "invalid"
	case errors.Is(err, work.ErrUnavailable):
		return "disabled"
	}
	return ""
}
