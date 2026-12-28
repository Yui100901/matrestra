package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func variableChange(in api.VariableBatch, v api.VariableEdit) api.SettingChange {
	return api.SettingChange{SettingScope: in.SettingScope, Name: v.Name, Kind: v.Kind, Value: v.Value, Base: v.Base, Change: in.Change}
}

// Always plan against the complete, pre-edit view. Rechecking the same
// digest on apply also covers inherited values revealed by a removal.
func (s *Service) inspectVariables(ctx context.Context, tx *sql.Tx, a access.Subject, in api.VariableBatch) (api.VariablePreview, error) {
	var out api.VariablePreview
	if len(in.Items) == 0 || len(in.Items) > 256 {
		return out, access.ErrInvalid
	}
	seen := make(map[string]bool, len(in.Items))
	delta := 0
	for _, v := range in.Items {
		if seen[v.Name] {
			return out, access.ErrInvalid
		}
		seen[v.Name] = true
		impact, err := s.inspectVariable(ctx, tx, a, variableChange(in, v), v.Remove, true)
		if err != nil {
			return out, err
		}
		if v.Remove {
			delta--
		} else if impact.Before == nil || impact.Before.SettingScope != in.SettingScope {
			delta++
		}
		out.Impacts = append(out.Impacts, impact)
	}
	if err := checkVariableCount(ctx, tx, a.Space, in.SettingScope, delta); err != nil {
		return out, err
	}
	raw, err := json.Marshal(struct {
		Batch   api.VariableBatch
		Impacts []api.SettingImpact
	}{in, out.Impacts})
	if err != nil {
		return out, err
	}
	hash := sha256.Sum256(raw)
	out.Stamp = hex.EncodeToString(hash[:])
	return out, nil
}

func (s *Service) PreviewVariables(ctx context.Context, in api.VariableBatch) (api.VariablePreview, error) {
	var out api.VariablePreview
	err := s.Run(ctx, "projects.variables_preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = s.inspectVariables(ctx, tx, a, in)
		return err
	})
	if err != nil {
		return api.VariablePreview{}, err
	}
	return out, nil
}
func (s *Service) ReviewVariables(ctx context.Context, in api.VariableReview) (api.Ticket, error) {
	return s.Acknowledge(ctx, "projects.variables_publish", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		plan, err := s.inspectVariables(ctx, tx, a, in.Batch)
		if err != nil {
			return nil, err
		}
		if plan.Stamp != in.Stamp {
			return nil, access.ErrConflict
		}
		return plan.Stamp, nil
	})
}
func (s *Service) ApplyVariables(ctx context.Context, in api.VariableApply) (api.Done, error) {
	err := s.Run(ctx, "projects.variables_apply", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		plan, err := s.inspectVariables(ctx, tx, a, in.Batch)
		if err != nil {
			return err
		}
		if err := s.ConsumeImpact(ctx, tx, in.Token, "projects.variables_publish", plan.Stamp); err != nil {
			return err
		}
		if err := advanceSet(ctx, tx, a.Space, in.Batch.SettingScope, plan.Impacts[0].SetRevision); err != nil {
			return err
		}
		for i, v := range in.Batch.Items {
			if !v.Remove {
				if err := s.storeSetting(ctx, tx, a, variableChange(in.Batch, v), plan.Impacts[i], new(api.Setting)); err != nil {
					return err
				}
				continue
			}
			result, err := tx.ExecContext(ctx, "UPDATE project_settings SET active=0 WHERE space_id=? AND id=? AND active=1 AND version=?", a.Space, v.Base.ID, v.Base.Version)
			if err != nil {
				return err
			}
			if n, err := result.RowsAffected(); err != nil || n != 1 {
				return access.ErrConflict
			}
			if err := s.Audit(ctx, tx, a, "projects.variable_remove", v.Base.ID+"."+strconv.FormatInt(v.Base.Version, 10)); err != nil {
				return err
			}
		}
		return nil
	})
	return api.Done{OK: err == nil}, err
}
