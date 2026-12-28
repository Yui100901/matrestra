package app

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func validOptions(v api.DeliveryOptions) bool {
	return v.Parallel >= 0 && v.Parallel <= 100 && v.BuildTimeout >= 0 && v.BuildTimeout <= 1800 &&
		(v.WorkspaceRoot == "" || domain.WorkspaceRoot(v.WorkspaceRoot))
}

func inherit(v, parent api.DeliveryOptions) api.DeliveryOptions {
	if v.Parallel == 0 {
		v.Parallel = parent.Parallel
	}
	if v.WorkspaceRoot == "" {
		v.WorkspaceRoot = parent.WorkspaceRoot
	}
	if v.BuildTimeout == 0 {
		v.BuildTimeout = parent.BuildTimeout
	}
	return v
}

// The caller must have authorized the exact project. Use the command
// transaction for inherited and local settings and for execution rechecks.
func runtimeSettings(ctx context.Context, tx *sql.Tx, space, project string) (api.DeliveryRuntime, error) {
	var out api.DeliveryRuntime
	out.ProjectID = project
	out.Defaults = api.DeliveryOptions{Parallel: 1, WorkspaceRoot: "/tmp", BuildTimeout: 300}
	load := func(id string, rev *int64, options *api.DeliveryOptions) error {
		err := tx.QueryRowContext(ctx, `SELECT revision,parallel,workspace_root,timeout_seconds FROM delivery_execution_settings
 WHERE space_id=? AND project_id=?`, space, id).Scan(rev, &options.Parallel, &options.WorkspaceRoot, &options.BuildTimeout)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err == nil && !validOptions(*options) {
			return access.ErrInvalid
		}
		return err
	}
	if project != "" {
		var defaults api.DeliveryOptions
		if err := load("", &out.DefaultRevision, &defaults); err != nil {
			return out, err
		}
		out.Defaults = inherit(defaults, out.Defaults)
	}
	if err := load(project, &out.Revision, &out.Values); err != nil {
		return out, err
	}
	out.Effective = inherit(out.Values, out.Defaults)
	return out, nil
}

func (s *Service) executionSettings(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (api.DeliveryRuntime, error) {
	editable := true
	if id == "" {
		if err := s.Bus.Require(ctx, tx, "delivery"); err != nil {
			return api.DeliveryRuntime{}, access.ErrDenied
		}
		if err := s.Check(ctx, tx, "platform.modules"); err != nil {
			return api.DeliveryRuntime{}, err
		}
	} else {
		if _, err := s.authorize(ctx, tx, a, id, ""); err != nil {
			return api.DeliveryRuntime{}, err
		}
		sc := projects.Scope(id)
		editable = s.Demand(ctx, tx, "projects.manage", sc) == nil && s.Demand(ctx, tx, "delivery.configure", sc) == nil
	}
	out, err := runtimeSettings(ctx, tx, a.Space, id)
	out.Editable = editable
	return out, err
}

func (s *Service) ExecutionSettings(ctx context.Context, in api.DeliveryRuntimeQuery) (api.DeliveryRuntime, error) {
	var out api.DeliveryRuntime
	err := s.Run(ctx, "delivery.runtime", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = s.executionSettings(ctx, tx, a, in.ProjectID)
		return err
	})
	return out, err
}

func (s *Service) SaveExecutionSettings(ctx context.Context, in api.DeliveryRuntimeChange) (api.DeliveryRuntime, error) {
	var out api.DeliveryRuntime
	err := s.Run(ctx, "delivery.runtime_save", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		old, err := s.executionSettings(ctx, tx, a, in.ProjectID)
		if err != nil {
			return err
		}
		if !old.Editable {
			return access.ErrDenied
		}
		if old.Revision != in.Revision || old.DefaultRevision != in.DefaultRevision {
			return access.ErrConflict
		}
		if !validOptions(in.Values) {
			return access.ErrInvalid
		}
		if old.Values == in.Values {
			out = old
			return nil
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO delivery_execution_settings(space_id,project_id,revision,parallel,workspace_root,timeout_seconds)
 VALUES(?,?,?,?,?,?) ON CONFLICT(space_id,project_id) DO UPDATE SET revision=excluded.revision,parallel=excluded.parallel,
 workspace_root=excluded.workspace_root,timeout_seconds=excluded.timeout_seconds`, a.Space, in.ProjectID, in.Revision+1, in.Values.Parallel, in.Values.WorkspaceRoot, in.Values.BuildTimeout)
		if err != nil {
			return err
		}
		out, err = s.executionSettings(ctx, tx, a, in.ProjectID)
		if err != nil {
			return err
		}
		target := in.ProjectID
		if target == "" {
			target = "space"
		}
		return s.Audit(ctx, tx, a, "delivery.runtime_save", target+"."+strconv.FormatInt(out.Revision, 10))
	})
	if err != nil {
		return api.DeliveryRuntime{}, err
	}
	return out, nil
}
