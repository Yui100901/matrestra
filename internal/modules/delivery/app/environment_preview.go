package app

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const maxEnvironmentSources = 40

func (s *Service) layerValues(ctx context.Context, tx *sql.Tx, a access.Subject, project string, source api.GraphEnvironmentSource) (map[string]string, error) {
	switch source.Kind {
	case "file":
		return s.fileValues(ctx, tx, a, project, source)
	case "set":
		if source.SetID == "" || source.Revision <= 0 || source != (api.GraphEnvironmentSource{Kind: "set", SetID: source.SetID, Revision: source.Revision}) {
			return nil, access.ErrInvalid
		}
		if s.ResolveSet == nil {
			return nil, access.ErrDenied
		}
		layer, err := s.ResolveSet(ctx, tx, a, project, source.SetID, source.Revision)
		if err != nil {
			return nil, err
		}
		values := map[string]string{}
		for _, v := range layer {
			if v.ProjectID != project || v.SetID != source.SetID || v.Environment != "" {
				return nil, access.ErrDenied
			}
			if _, duplicate := values[v.Name]; duplicate {
				return nil, access.ErrConflict
			}
			values[v.Name] = v.Value
		}
		return values, nil
	default:
		return nil, access.ErrInvalid
	}
}

// Engine assembly calls this for every save, publication, manual launch
// and worker authorization. The user may never supply inline file contents.
func (s *Service) CheckEnvironmentSources(ctx context.Context, tx *sql.Tx, a access.Subject, project string, sources []api.GraphEnvironmentSource) error {
	_, err := s.resolvePreview(ctx, tx, a, api.GraphEnvironmentQuery{ProjectID: project, Sources: sources})
	return err
}
func (s *Service) resolvePreview(ctx context.Context, tx *sql.Tx, a access.Subject, in api.GraphEnvironmentQuery) (environment, error) {
	if in.ProjectID == "" || len(in.Sources) == 0 || len(in.Sources) > maxEnvironmentSources || len(in.Parameters) > 32 {
		return environment{}, access.ErrInvalid
	}
	if _, err := s.authorize(ctx, tx, a, in.ProjectID, ""); err != nil {
		return environment{}, err
	}
	for _, v := range in.Sources {
		if v.Kind != "file" && v.Kind != "set" {
			return environment{}, access.ErrInvalid
		}
	}
	machine := api.ProjectUse{ProjectID: in.ProjectID, Environment: in.Environment}
	return s.resolveEnvironment(ctx, tx, a, machine, in.Environment != "", graphVariables(in.Parameters, in.Sources)...)
}

func (s *Service) EnvironmentPreview(ctx context.Context, in api.GraphEnvironmentQuery) (api.GraphEnvironmentPreview, error) {
	var out api.GraphEnvironmentPreview
	if in.ProjectID == "" || len(in.Sources) == 0 || len(in.Sources) > maxEnvironmentSources || len(in.Parameters) > 32 {
		return out, access.ErrInvalid
	}
	for _, p := range in.Parameters {
		if p.Setting == nil || p.Default != nil || len(p.Options) > 0 || len(p.Overrides) > 0 {
			return out, access.ErrInvalid
		}
	}
	in.Sources = slices.Clone(in.Sources)
	indexed := map[string]bool{}
	for i, v := range in.Sources {
		if v.Kind != "file" || v.Reference != "" {
			continue
		}
		if s.environmentFiles == nil || v.LockID == "" {
			return out, access.ErrInvalid
		}
		in.Sources[i].Path = strings.TrimPrefix(v.Path, "./")
		indexed[v.LockID] = true
	}
	// Limit memory to one legacy inline workspace at a time.
	for lock := range indexed {
		var b bundle
		err := s.LocalRead(ctx, "delivery.environment_preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
			var err error
			b, err = s.workspace(ctx, tx, a, in.ProjectID, lock)
			return err
		})
		if err != nil {
			return out, err
		}
		if err = s.indexFiles(ctx, b, in.Sources); err != nil {
			return out, err
		}
	}
	err := s.LocalRead(ctx, "delivery.environment_preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		env, err := s.resolvePreview(ctx, tx, a, in)
		if err != nil {
			return err
		}
		out = api.GraphEnvironmentPreview{Sources: in.Sources, Layers: env.layers}
		return nil
	})
	if err != nil {
		return api.GraphEnvironmentPreview{}, err
	}
	return out, nil
}
