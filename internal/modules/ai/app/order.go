package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const configure = "ai.models.configure"

func (s *Service) order(ctx context.Context, tx *sql.Tx, space, revision string) (api.AssistantOrder, error) {
	var p api.AssistantOrder
	var data []byte
	err := tx.QueryRowContext(ctx, `SELECT revision,catalog,aliases,budget_ms FROM ai_model_order WHERE space_id=?`, space).Scan(&p.Revision, &p.Catalog, &data, &p.BudgetMS)
	if errors.Is(err, sql.ErrNoRows) {
		return api.AssistantOrder{Catalog: revision, IDs: []string{}, BudgetMS: 20000}, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &p.IDs)
	}
	return p, err
}

func (s *Service) ModelSettings(ctx context.Context) (api.AssistantModels, error) {
	var out api.AssistantModels
	err := s.Run(ctx, "ai.models", "ai.use", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		data, err := s.catalog(ctx, tx, a.Space)
		if err != nil {
			return err
		}
		current := data.models
		order, err := s.order(ctx, tx, a.Space, current.Revision())
		if err != nil {
			return err
		}
		out = api.AssistantModels{Order: order, Catalog: current.Revision(), Available: current.Models(), State: "configured"}
		if len(out.Available) > 0 && s.Authority.Check(ctx, tx, "ai.manage") != nil {
			// The alias is sufficient for reading the attempt history. Endpoint
			// details and binding targets are for the catalog administrator.
			for i, m := range out.Available {
				out.Available[i] = api.AssistantModel{ID: m.ID, TimeoutMS: m.TimeoutMS}
			}
		}
		switch {
		case current == nil:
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
	Impact  api.AssistantOrderImpact
}

func (s *Service) inspectOrder(ctx context.Context, tx *sql.Tx, a access.Subject, order api.AssistantOrder) (changeOrder, error) {
	data, err := s.catalog(ctx, tx, a.Space)
	if err != nil {
		return changeOrder{}, err
	}
	prior, err := s.order(ctx, tx, a.Space, data.models.Revision())
	if err != nil {
		return changeOrder{}, err
	}
	if order.Revision != prior.Revision || order.Catalog != data.models.Revision() {
		return changeOrder{}, access.ErrConflict
	}
	next, err := data.models.Select(order)
	if err != nil {
		return changeOrder{}, access.ErrInvalid
	}
	// A changed catalogue invalidates the previous route. The same alias
	// might now refer to a completely different host.
	current := []api.AssistantModel{}
	if prior.Catalog == order.Catalog {
		current, err = data.models.Select(prior)
		if err != nil {
			return changeOrder{}, access.ErrConflict
		}
	}
	impact := api.AssistantOrderImpact{Current: current, Next: next, BudgetMS: prior.BudgetMS}
	for _, candidate := range next {
		if !slices.ContainsFunc(current, func(m api.AssistantModel) bool { return m.Host == candidate.Host }) {
			impact.RequiresProof = true
			break
		}
	}
	stamp, err := s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: "ai.manage"})
	return changeOrder{Subject: a, Order: order, Stamp: stamp, Impact: impact}, err
}

func (s *Service) OrderPreview(ctx context.Context, order api.AssistantOrder) (api.AssistantOrderImpact, error) {
	var plan changeOrder
	err := s.Run(ctx, "ai.models.preview", "ai.manage", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		plan, err = s.inspectOrder(ctx, tx, a, order)
		return err
	})
	if err != nil {
		return api.AssistantOrderImpact{}, err
	}
	return plan.Impact, nil
}

func (s *Service) ReviewOrder(ctx context.Context, in api.AssistantOrderReview) (api.Ticket, error) {
	plan, err := s.OrderPreview(ctx, in.Order)
	if err != nil {
		return api.Ticket{}, err
	}
	inspect := func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		cmd, err := s.inspectOrder(ctx, tx, a, in.Order)
		if err != nil {
			return nil, err
		}
		if plan.RequiresProof != cmd.Impact.RequiresProof {
			return nil, access.ErrConflict
		}
		return cmd, nil
	}
	if plan.RequiresProof {
		return s.Confirm(ctx, in.Proof, configure, "ai.manage", inspect)
	}
	return s.Acknowledge(ctx, configure, "ai.manage", inspect)
}

func (s *Service) ApplyOrder(ctx context.Context, in api.AssistantOrderApply) (api.AssistantOrder, error) {
	var out api.AssistantOrder
	err := s.Run(ctx, configure, "ai.manage", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		cmd, err := s.inspectOrder(ctx, tx, a, in.Order)
		if err != nil {
			return err
		}
		if cmd.Impact.RequiresProof {
			err = s.Consume(ctx, tx, in.Token, configure, cmd)
		} else {
			err = s.ConsumeImpact(ctx, tx, in.Token, configure, cmd)
		}
		if err != nil {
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
