package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/runtimeenv"
)

// DeliveryVariables resolves the machine's environment under the worker's
// actual actor, not the project owner, editor or deployment approver.
func (s *Service) DeliveryVariables(ctx context.Context, tx *sql.Tx, a access.Subject, scope api.SettingScope) ([]api.Setting, error) {
	if scope.ProjectID == "" || scope.Environment == "" || scope.SetID != "" {
		return nil, access.ErrInvalid
	}
	if err := s.Bus.Require(ctx, tx, "projects"); err != nil {
		return nil, err
	}
	if err := s.settingScope(ctx, tx, a, scope, false); err != nil {
		if errors.Is(err, access.ErrDenied) {
			// A delivery grant alone does not authorize reading variables.
			return nil, nil
		}
		return nil, err
	}
	values, err := s.effective(ctx, tx, a, scope, "")
	if err != nil {
		return nil, err
	}
	// Historical settings were allowed to use names outside the runtime
	// namespace. Never pass these on to a command or a service manager.
	return slices.DeleteFunc(values, func(v api.Setting) bool {
		return !runtimeenv.Valid(v.Name, v.Value)
	}), nil
}

// DeliverySet contributes this exact named layer only. Project defaults
// have already been resolved for the target and must not be reapplied.
func (s *Service) DeliverySet(ctx context.Context, tx *sql.Tx, a access.Subject, project, id string, revision int64) ([]api.Setting, error) {
	if project == "" || id == "" || revision <= 0 {
		return nil, access.ErrInvalid
	}
	if err := s.Bus.Require(ctx, tx, "projects"); err != nil {
		return nil, access.ErrDenied
	}
	scope := api.SettingScope{ProjectID: project, SetID: id}
	if err := s.settingScope(ctx, tx, a, scope, false); err != nil {
		return nil, err
	}
	set, err := lookupSet(ctx, tx, a.Space, project, id)
	if err != nil {
		return nil, err
	}
	if set.Archived || set.Revision != revision {
		return nil, access.ErrConflict
	}
	all, err := s.effective(ctx, tx, a, scope, "")
	if err != nil {
		return nil, err
	}
	out := slices.DeleteFunc(all, func(v api.Setting) bool { return v.SetID != id || v.ProjectID != project })
	for _, v := range out {
		if !runtimeenv.Valid(v.Name, v.Value) {
			return nil, access.ErrInvalid
		}
	}
	return out, nil
}
