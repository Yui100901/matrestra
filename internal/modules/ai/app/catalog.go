package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai/model"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const (
	editCatalog   = "ai.catalog"
	catalogChange = "ai.catalog.change"
)

type catalog struct {
	entries []api.AssistantEndpoint
	models  *model.Catalog
	version int64
}

func (s *Service) catalog(ctx context.Context, tx *sql.Tx, space string) (catalog, error) {
	var raw []byte
	var data catalog
	err := tx.QueryRowContext(ctx, "SELECT revision,endpoints FROM ai_model_catalog WHERE space_id=?", space).Scan(&data.version, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return catalog{models: s.Models}, nil
	}
	if err != nil {
		return data, err
	}
	if json.Unmarshal(raw, &data.entries) != nil || data.entries == nil {
		return data, access.ErrConflict
	}
	data.models, err = s.Models.Extend(data.entries, data.version)
	return data, err
}

// ModelCount uses the same conflict resolution and scope as model selection.
// Neither credential references nor remote model responses are consulted.
func (s *Service) ModelCount(ctx context.Context, tx *sql.Tx, space string) (int, error) {
	c, err := s.catalog(ctx, tx, space)
	if err != nil {
		return 0, err
	}
	return len(c.models.Models()), nil
}

func (s *Service) catalogView(ctx context.Context, tx *sql.Tx, a access.Subject) (api.AssistantCatalog, error) {
	data, err := s.catalog(ctx, tx, a.Space)
	if err != nil {
		return api.AssistantCatalog{}, err
	}
	out := api.AssistantCatalog{Catalog: data.models.Revision(), Adapters: []string{model.Chat}, Models: []api.AssistantCatalogItem{}, InvalidPreset: s.Models == nil}
	presets := len(s.Models.Models())
	for i, m := range data.models.Models() {
		item := api.AssistantCatalogItem{Target: m.Target, Installed: i < presets, AssistantEndpoint: api.AssistantEndpoint{
			ID: m.ID, Model: m.Model, TimeoutMS: m.TimeoutMS, Adapter: model.Chat, Endpoint: m.Host}}
		if !item.Installed {
			for _, online := range data.entries {
				if online.ID == m.ID {
					item.AssistantEndpoint = online
					break
				}
			}
		}
		if s.Vault != nil {
			ref, err := s.Vault.ModelReference(ctx, tx, a, m.Target)
			if err == nil {
				item.Version = ref.Version
			} else if !errors.Is(err, access.ErrDenied) {
				return api.AssistantCatalog{}, err
			}
		}
		out.Models = append(out.Models, item)
	}
	return out, nil
}

func (s *Service) Catalog(ctx context.Context) (api.AssistantCatalog, error) {
	var out api.AssistantCatalog
	err := s.Run(ctx, "ai.catalog.read", editCatalog, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = s.catalogView(ctx, tx, a)
		return err
	})
	return out, err
}

type catalogPlan struct {
	Actor                   access.Subject
	Change                  api.AssistantCatalogChange
	Stamp, Next             string
	Revision, OrderRevision int64
	Entries                 []api.AssistantEndpoint
}

func (s *Service) inspectCatalog(ctx context.Context, tx *sql.Tx, a access.Subject, in api.AssistantCatalogChange) (catalogPlan, error) {
	plan := catalogPlan{Actor: a, Change: in}
	data, err := s.catalog(ctx, tx, a.Space)
	if err != nil {
		return plan, err
	}
	if data.models.Revision() != in.Catalog {
		return plan, access.ErrConflict
	}
	order, err := s.order(ctx, tx, a.Space, in.Catalog)
	if err != nil {
		return plan, err
	}
	// Editing an active destination must never redirect live conversations.
	// Disable its route first using the existing model priority workflow.
	if order.Catalog == in.Catalog && slices.Contains(order.IDs, in.Item.ID) {
		return plan, access.ErrConflict
	}
	installed := slices.ContainsFunc(s.Models.Models(), func(m api.AssistantModel) bool { return m.ID == in.Item.ID })
	entries := data.entries
	index := slices.IndexFunc(entries, func(x api.AssistantEndpoint) bool { return x.ID == in.Item.ID })
	switch in.Action {
	case "add":
		if installed || index >= 0 {
			return plan, access.ErrConflict
		}
		entries = append(entries, in.Item)
	case "edit":
		if installed || index < 0 || entries[index] == in.Item {
			return plan, access.ErrConflict
		}
		entries[index] = in.Item
	case "remove":
		if index < 0 || in.Item != (api.AssistantEndpoint{ID: in.Item.ID}) {
			return plan, access.ErrInvalid
		}
		entries = slices.Delete(entries, index, index+1)
	default:
		return plan, access.ErrInvalid
	}
	slices.SortFunc(entries, func(a, b api.AssistantEndpoint) int { return strings.Compare(a.ID, b.ID) })
	next, err := s.Models.Extend(entries, data.version+1)
	if err != nil {
		return plan, access.ErrInvalid
	}
	plan.Revision, plan.OrderRevision, plan.Next, plan.Entries = data.version+1, order.Revision, next.Revision(), entries
	plan.Stamp, err = s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: editCatalog})
	return plan, err
}

func (s *Service) ReviewCatalog(ctx context.Context, in api.AssistantCatalogChange) (api.Ticket, error) {
	return s.Acknowledge(ctx, catalogChange, editCatalog, func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.inspectCatalog(ctx, tx, a, in)
	})
}

func (s *Service) ApplyCatalog(ctx context.Context, in api.AssistantCatalogApply) (api.AssistantCatalog, error) {
	var out api.AssistantCatalog
	err := s.Run(ctx, catalogChange, editCatalog, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		plan, err := s.inspectCatalog(ctx, tx, a, in.Change)
		if err != nil {
			return err
		}
		if err = s.ConsumeImpact(ctx, tx, in.Token, catalogChange, plan); err != nil {
			return err
		}
		raw, err := json.Marshal(plan.Entries)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO ai_model_catalog(space_id,revision,endpoints,changed_by,changed_at)
            VALUES(?,?,?,?,?) ON CONFLICT(space_id) DO UPDATE SET revision=excluded.revision,endpoints=excluded.endpoints,
            changed_by=excluded.changed_by,changed_at=excluded.changed_at`,
			a.Space, plan.Revision, string(raw), a.Member, s.Bus.Now().UnixMilli()); err != nil {
			return err
		}
		// Only inactive aliases can change here. Preserve the active selection
		// and never reactivate an order made stale by an installation change.
		if _, err = tx.ExecContext(ctx, "UPDATE ai_model_order SET catalog=? WHERE space_id=? AND catalog=? AND revision=?",
			plan.Next, a.Space, in.Change.Catalog, plan.OrderRevision); err != nil {
			return err
		}
		if err = s.Audit(ctx, tx, a, "ai.catalog."+in.Change.Action, in.Change.Item.ID); err != nil {
			return err
		}
		out, err = s.catalogView(ctx, tx, a)
		return err
	})
	if err != nil {
		return api.AssistantCatalog{}, err
	}
	return out, nil
}
