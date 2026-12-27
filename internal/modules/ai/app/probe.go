package app

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai/agent"
	"github.com/Yui100901/matrestra/internal/modules/ai/model"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Model connectivity is separate from the adapter and tool policy. The caller
// cannot supply a prompt or an arbitrary endpoint. No generated text leaves
// this method and neither requests nor remote errors are written to audit.
func (s *Service) TestModel(ctx context.Context, in api.AssistantModelTest) (api.AssistantModelProbe, error) {
	var out api.AssistantModelProbe
	var current *model.Catalog
	var actor access.Subject
	var stamp string
	var endpoint api.AssistantModel
	var binding api.VaultReference
	validate := func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if s.Vault == nil {
			return access.ErrDenied
		}
		data, err := s.catalog(ctx, tx, a.Space)
		if err != nil {
			return err
		}
		if data.models.Revision() != in.Catalog {
			return access.ErrConflict
		}
		models, err := data.models.Select(api.AssistantOrder{Catalog: in.Catalog, IDs: []string{in.ID}, BudgetMS: 1000})
		if err != nil || len(models) != 1 {
			return access.ErrInvalid
		}
		granted, err := s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: editCatalog}, access.ObjectCheck{Point: "vault.use"})
		if err != nil {
			return err
		}
		ref, err := s.Vault.ModelReference(ctx, tx, a, models[0].Target)
		if err != nil {
			return err
		}
		if current == nil {
			current, actor, stamp, endpoint, binding = data.models, a, granted, models[0], ref
		} else if actor != a || granted != stamp || endpoint != models[0] || binding != ref {
			return access.ErrConflict
		}
		return nil
	}
	if err := s.Run(ctx, "ai.catalog.test", editCatalog, validate); err != nil {
		return out, err
	}
	call, cancel := context.WithTimeout(ctx, time.Duration(endpoint.TimeoutMS)*time.Millisecond+time.Second)
	defer cancel()
	_, attempts, err := model.Run(call, []api.AssistantModel{endpoint}, func(slot context.Context, m api.AssistantModel) (string, error) {
		err := s.Vault.WithConsumer(slot, actor, binding.CredentialID, binding.VaultUse,
			func(ctx context.Context, tx *sql.Tx) error { return validate(ctx, tx, actor) },
			func(key []byte) error {
				_, err := current.Complete(slot, m, agent.Prompt{System: "A connection check. Respond with OK.", User: "ping"}, key)
				return err
			})
		return "", err
	})
	if errors.Is(err, access.ErrDenied) || errors.Is(err, access.ErrConflict) {
		return out, err
	}
	if len(attempts) != 1 {
		return out, access.ErrConflict
	}
	result := attempts[0]
	err = s.Run(ctx, "ai.catalog.test", editCatalog, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := validate(ctx, tx, a); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "ai.catalog.test."+result.State, endpoint.ID)
	})
	if err != nil {
		return out, err
	}
	return api.AssistantModelProbe{State: result.State, DurationMS: result.DurationMS, Version: binding.Version}, nil
}
