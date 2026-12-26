package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const configure = "ai.models.configure"

func (s *Service) order(ctx context.Context, tx *sql.Tx, space string) (api.AssistantOrder, error) {
	var p api.AssistantOrder
	var data []byte
	err := tx.QueryRowContext(ctx, `SELECT revision,catalog,aliases,budget_ms FROM ai_model_order WHERE space_id=?`, space).Scan(&p.Revision, &p.Catalog, &data, &p.BudgetMS)
	if errors.Is(err, sql.ErrNoRows) {
		return api.AssistantOrder{Catalog: s.Models.Revision(), IDs: []string{}, BudgetMS: 20000}, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &p.IDs)
	}
	return p, err
}

func (s *Service) ModelSettings(ctx context.Context) (api.AssistantModels, error) {
	var out api.AssistantModels
	err := s.Run(ctx, "ai.models", "ai.use", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		order, err := s.order(ctx, tx, a.Space)
		if err != nil {
			return err
		}
		out = api.AssistantModels{Order: order, Catalog: s.Models.Revision(), Available: s.Models.Models(), State: "configured"}
		if len(out.Available) > 0 && s.Authority.Check(ctx, tx, "ai.manage") != nil {
			// The alias is sufficient for reading the attempt history. Endpoint
			// details and binding targets are for the catalog administrator.
			for i, m := range out.Available {
				out.Available[i] = api.AssistantModel{ID: m.ID, TimeoutMS: m.TimeoutMS}
			}
		}
		switch {
		case s.Models == nil:
			out.State = "invalid"
		case out.Catalog != order.Catalog:
			out.State = "stale"
		case len(out.Available) == 0:
			out.State = "offline"
		case len(order.IDs) == 0:
			out.State = "disabled"
		}
		return nil
	})
	return out, err
}

type changeOrder struct {
	Subject access.Subject
	Stamp   string
	Order   api.AssistantOrder
}

func (s *Service) inspectOrder(ctx context.Context, tx *sql.Tx, a access.Subject, order api.AssistantOrder) (changeOrder, error) {
	prior, err := s.order(ctx, tx, a.Space)
	if err != nil {
		return changeOrder{}, err
	}
	if order.Revision != prior.Revision || order.Catalog != s.Models.Revision() {
		return changeOrder{}, access.ErrConflict
	}
	if _, err = s.Models.Select(order); err != nil {
		return changeOrder{}, access.ErrInvalid
	}
	stamp, err := s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: "ai.manage"})
	return changeOrder{Subject: a, Order: order, Stamp: stamp}, err
}

func (s *Service) ReviewOrder(ctx context.Context, in api.AssistantOrderReview) (api.Ticket, error) {
	return s.Confirm(ctx, in.Proof, configure, "ai.manage", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.inspectOrder(ctx, tx, a, in.Order)
	})
}

func (s *Service) ApplyOrder(ctx context.Context, in api.AssistantOrderApply) (api.AssistantOrder, error) {
	var out api.AssistantOrder
	err := s.Run(ctx, configure, "ai.manage", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		cmd, err := s.inspectOrder(ctx, tx, a, in.Order)
		if err != nil {
			return err
		}
		if err = s.Consume(ctx, tx, in.Token, configure, cmd); err != nil {
			return err
		}
		out = cmd.Order
		out.Revision++
		ids, err := json.Marshal(out.IDs)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO ai_model_order(space_id,revision,catalog,aliases,budget_ms,changed_by,changed_at)
  VALUES(?,?,?,?,?,?,?) ON CONFLICT(space_id) DO UPDATE SET revision=excluded.revision,catalog=excluded.catalog,aliases=excluded.aliases,budget_ms=excluded.budget_ms,changed_by=excluded.changed_by,changed_at=excluded.changed_at`,
			a.Space, out.Revision, out.Catalog, string(ids), out.BudgetMS, a.Member, s.Bus.Now().UnixMilli()); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, configure, a.Space)
	})
	if err != nil {
		return api.AssistantOrder{}, err
	}
	return out, nil
}
