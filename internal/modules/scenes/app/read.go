package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/modules/scenes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func label(r api.OperationRef) string {
	return r.InstanceID + "." + r.Key + "." + strconv.FormatInt(r.Version, 10)
}

func each[T any](rows *sql.Rows, visit func(T)) error {
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var v T
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			return err
		}
		visit(v)
	}
	return rows.Err()
}

func affected(ctx context.Context, tx *sql.Tx, space, id string, revision int64) ([]api.OperationRef, error) {
	rows, err := tx.QueryContext(ctx, "SELECT body FROM scene_operations WHERE space_id=? AND instance_id=? AND disabled=0 ORDER BY name,version", space, id)
	if err != nil {
		return nil, err
	}
	out := []api.OperationRef{}
	err = each(rows, func(o operation) {
		if o.View.BindingRevision == revision {
			out = append(out, o.View.Ref)
		}
	})
	return out, err
}

func (s *Service) Catalog(ctx context.Context, ref api.ProjectRef) (api.SceneCatalog, error) {
	out := api.SceneCatalog{Access: []api.SceneAccess{}, Templates: []api.SceneTemplate{}, Instances: []api.SceneInstance{}, Operations: []api.SceneOperation{}, Devices: s.Node != nil, Flows: s.Graphs != nil}
	err := s.Run(ctx, "scenes.catalog", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Demand(ctx, tx, "projects.read", projects.Scope(ref.ID)); err != nil {
			return err
		}
		visible, err := s.ScopeFilter(ctx, tx, "scenes.read")
		if err != nil {
			return err
		}
		if err := s.workspace(ctx, tx, a.Space, ref.ID); err != nil {
			return err
		}
		// A grant on another project or sibling instance must not make
		// this catalog appear editable. Resolve each permission once.
		rights := map[string]access.Filter{}
		for _, point := range []string{"scenes.define", "scenes.bind", "scenes.publish", "scenes.automate", "scenes.run"} {
			allow, err := s.ScopeFilter(ctx, tx, point)
			if errors.Is(err, access.ErrDenied) {
				allow = func(api.Scope) bool { return false }
			} else if err != nil {
				return err
			}
			rights[point] = allow
		}
		project := projects.Scope(ref.ID)
		out.CanDefine = visible(project) && rights["scenes.define"](project)
		out.CanBind = visible(project) && rights["scenes.bind"](project)
		instances := map[string]bool{}
		templates := map[api.TypeRef]bool{}
		rows, err := tx.QueryContext(ctx, "SELECT body FROM scene_instances WHERE space_id=? AND project_id=? ORDER BY id", a.Space, ref.ID)
		if err != nil {
			return err
		}
		if err = each(rows, func(x instance) {
			v := x.View
			scope := contract.Scope(v)
			if visible(scope) {
				publish := rights["scenes.publish"](scope)
				out.Access = append(out.Access, api.SceneAccess{
					InstanceID: v.ID, Publish: publish && rights["scenes.automate"](scope),
					Disable: publish, Run: rights["scenes.run"](scope),
				})
				instances[v.ID] = true
				templates[api.TypeRef{ID: v.TemplateID, Version: v.TemplateVersion}] = true
				out.Instances = append(out.Instances, v)
			}
		}); err != nil {
			return err
		}
		all := visible(projects.Scope(ref.ID))
		rows, err = tx.QueryContext(ctx, "SELECT body FROM scene_templates WHERE space_id=? AND project_id=? ORDER BY id,version DESC", a.Space, ref.ID)
		if err != nil {
			return err
		}
		if err = each(rows, func(t api.SceneTemplate) {
			if all || templates[api.TypeRef{ID: t.ID, Version: t.Version}] {
				out.Templates = append(out.Templates, t)
			}
		}); err != nil {
			return err
		}
		rows, err = tx.QueryContext(ctx, `SELECT o.body FROM scene_operations o JOIN scene_instances i ON i.space_id=o.space_id AND i.id=o.instance_id
 WHERE i.space_id=? AND i.project_id=? ORDER BY o.instance_id,o.name,o.version DESC`, a.Space, ref.ID)
		if err != nil {
			return err
		}
		return each(rows, func(o operation) {
			if instances[o.View.Ref.InstanceID] {
				out.Operations = append(out.Operations, o.View)
			}
		})
	})
	if err != nil {
		return api.SceneCatalog{}, err
	}
	return out, nil
}
