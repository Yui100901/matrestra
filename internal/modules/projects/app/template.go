package app

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// TemplateSettings maps only the same typed keys in the explicitly chosen
// project layer. Inherited defaults cannot stand in for a missing binding.
// The result contains version references only, never values or change notes.
func (s *Service) TemplateSettings(ctx context.Context, tx *sql.Tx, a access.Subject, q contract.TemplateRequest) (contract.TemplateResource, error) {
	var out contract.TemplateResource
	if err := s.Bus.Require(ctx, tx, "projects"); err != nil || q.Project == "" || len(q.Variables) == 0 {
		return out, access.ErrDenied
	}
	scope := api.SettingScope{ProjectID: q.Project}
	if q.Options && !q.Source {
		return s.templateOptions(ctx, tx, a, scope, q)
	}
	var revision int64
	switch q.Kind {
	case "variables":
		id, rev, ok := strings.Cut(q.Ref, "@")
		if !q.Source {
			n, err := strconv.ParseInt(rev, 10, 64)
			if !ok || err != nil || n < 1 || strconv.FormatInt(n, 10) != rev {
				return out, access.ErrInvalid
			}
			revision = n
		}
		scope.SetID = id
		if id == "" {
			return out, access.ErrInvalid
		}
	case "settings":
		if env, ok := strings.CutPrefix(q.Ref, "environment:"); ok && env != "" {
			scope.Environment = env
		} else if q.Ref != "project" {
			return out, access.ErrInvalid
		}
	default:
		return out, access.ErrInvalid
	}
	if err := s.settingScope(ctx, tx, a, scope, false); err != nil {
		return out, err
	}
	out.Description = "项目默认变量"
	if scope.SetID != "" {
		set, err := lookupSet(ctx, tx, a.Space, q.Project, scope.SetID)
		if err != nil || set.Archived || (!q.Source && set.Revision != revision) {
			return out, access.ErrConflict
		}
		out.Description = fmt.Sprintf("变量集合 %s · 修订 %d", set.Name, set.Revision)
		out.Stamp = fmt.Sprint(set.Revision)
	} else if scope.Environment != "" {
		var name string
		err := tx.QueryRowContext(ctx, "SELECT name,revision FROM project_environments WHERE space_id=? AND project_id=? AND id=?",
			a.Space, scope.ProjectID, scope.Environment).Scan(&name, &revision)
		if err != nil {
			return out, err
		}
		out.Description = fmt.Sprintf("环境变量 %s · 修订 %d", name, revision)
		out.Stamp = fmt.Sprint(revision)
	}
	keys := make([]string, 0, len(q.Variables))
	for _, want := range q.Variables {
		// Deliberately exclude value, fallback, old ID and change history.
		var next api.SettingRef
		var kind string
		err := tx.QueryRowContext(ctx, `SELECT id,version,kind FROM project_settings
 WHERE space_id=? AND project_id=? AND environment=? AND name=? AND active=1`,
			a.Space, q.Project, layerKey(scope), want.Name).Scan(&next.ID, &next.Version, &kind)
		if err != nil || kind != want.Kind || q.Source && (want.Setting == nil || next != *want.Setting) {
			return out, access.ErrConflict
		}
		out.Variables = append(out.Variables, api.GraphPort{Name: want.Name, Kind: kind, Label: want.Name, Required: want.Required, Setting: &next})
		keys = append(keys, fmt.Sprintf("%s v%d", want.Name, next.Version))
	}
	out.Description += " · " + strings.Join(keys, "，")
	return out, nil
}

// Test compatibility without loading any value. Options include only
// currently selectable destination layers with every requested key.
func (s *Service) templateOptions(ctx context.Context, tx *sql.Tx, a access.Subject, scope api.SettingScope, q contract.TemplateRequest) (contract.TemplateResource, error) {
	var out contract.TemplateResource
	if err := s.settingScope(ctx, tx, a, scope, false); err != nil {
		return out, err
	}
	required := map[string]string{}
	for _, p := range q.Variables {
		required[p.Name] = p.Kind
	}
	rows, err := tx.QueryContext(ctx, `SELECT d.environment,d.name,d.kind,COALESCE(v.id,''),COALESCE(v.name,''),COALESCE(v.revision,0),COALESCE(e.name,'')
 FROM project_settings d
 LEFT JOIN project_variable_sets v ON v.space_id=d.space_id AND v.project_id=d.project_id AND d.environment='set:'||v.id AND v.archived=0
 LEFT JOIN project_environments e ON e.space_id=d.space_id AND e.project_id=d.project_id AND e.id=d.environment
 WHERE d.space_id=? AND d.project_id=? AND d.active=1 AND (d.environment='' OR v.id IS NOT NULL OR e.id IS NOT NULL)
 ORDER BY d.environment,d.name`, a.Space, scope.ProjectID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	matches := map[string]int{}
	for rows.Next() {
		var layer, key, kind, id, set, env string
		var revision int64
		if err = rows.Scan(&layer, &key, &kind, &id, &set, &revision, &env); err != nil {
			return out, err
		}
		if required[key] != kind || (id != "") != (q.Kind == "variables") {
			continue
		}
		matches[layer]++
		if matches[layer] != len(required) {
			continue
		}
		option := api.GraphTemplateOption{Value: "project", Label: "项目默认"}
		if id != "" {
			option.Value = fmt.Sprintf("%s@%d", id, revision)
			option.Label = fmt.Sprintf("%s · 修订 %d", set, revision)
		} else if layer != "" {
			option.Value = "environment:" + layer
			option.Label = env
		}
		out.Options = append(out.Options, option)
	}
	return out, rows.Err()
}
