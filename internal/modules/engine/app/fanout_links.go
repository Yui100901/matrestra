package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type distribution struct {
	api.FanoutLink
	project string
	profile string
	route   api.FanoutRoute
}

// A link is not a listener. The first publication of each side must match
// the previewed plans. Any edits require the normal manual rule editor.
func (s *Service) distributions(ctx context.Context, tx *sql.Tx, a access.Subject, project, deploy string) ([]distribution, error) {
	if s.CheckProject == nil || s.CheckFanout == nil || project == "" {
		return nil, access.ErrDenied
	}
	read, err := s.ScopeFilter(ctx, tx, "engine.read")
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT f.project_id,f.profile,f.route,b.id,b.latest,d.id,d.latest,
 COALESCE(bv.digest=f.build_digest AND dv.digest=f.deploy_digest,0),
 COALESCE(bv.revision=b.revision AND dv.revision=d.revision,0),
 EXISTS(SELECT 1 FROM engine_rules r WHERE r.space_id=f.space_id AND r.graph_id=d.id AND r.version=d.latest AND
 r.source='UPSTREAM' AND r.upstream=b.id AND r.upstream_version=b.latest AND COALESCE(json_extract(CAST(r.spec AS TEXT),'$.event'),'')='')
 FROM engine_fanout f
 JOIN engine_graphs b ON b.space_id=f.space_id AND b.id=f.build_id AND b.project_id=f.project_id
 JOIN engine_graphs d ON d.space_id=f.space_id AND d.id=f.deploy_id AND d.project_id=f.project_id
 LEFT JOIN engine_versions bv ON bv.space_id=b.space_id AND bv.graph_id=b.id AND bv.version=b.latest
 LEFT JOIN engine_versions dv ON dv.space_id=d.space_id AND dv.graph_id=d.id AND dv.version=d.latest
 WHERE f.space_id=?1 AND f.project_id=?2 AND (?3='' OR f.deploy_id=?3)
 ORDER BY f.build_id,f.ordinal`, a.Space, project, deploy)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []distribution
	for rows.Next() {
		var v distribution
		var route []byte
		var same, published, exists bool
		if err = rows.Scan(&v.project, &v.profile, &route, &v.Build.ID, &v.Build.Version, &v.Deploy.ID, &v.Deploy.Version, &same, &published, &exists); err != nil {
			return nil, err
		}
		scope := contract.Scope(v.Deploy.ID)
		if !read(scope) || !read(contract.Scope(v.Build.ID)) {
			continue
		}
		if err = json.Unmarshal(route, &v.route); err != nil {
			return nil, err
		}
		v.Product = v.route.Product
		switch {
		case v.Build.Version < 1 || v.Deploy.Version < 1:
			v.State = "draft"
		case exists:
			v.State = "configured"
		case !published:
			v.State = "unpublished"
		case !same:
			v.State = "changed"
		case s.Demand(ctx, tx, "engine.rules", scope) != nil || s.Demand(ctx, tx, "engine.run", scope) != nil:
			v.State = "restricted"
		default:
			v.State = "ready"
			v.Rule = &api.RuleSpec{GraphID: v.Deploy.ID, Version: v.Deploy.Version, Entry: "start", Source: "UPSTREAM", Upstream: v.Build, Inputs: []api.GraphValue{},
				Artifact: &api.ArtifactBinding{End: "end", Output: api.ProductPort(v.Product.Name), Parameter: "artifact"}}
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Service) FanoutLinks(ctx context.Context, q api.ProjectRef) ([]api.FanoutLink, error) {
	out := []api.FanoutLink{}
	err := s.LocalRead(ctx, "engine.fanout_links", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if s.CheckProject == nil || q.ID == "" {
			return access.ErrDenied
		}
		if err := s.CheckProject(ctx, tx, a, q.ID, false); err != nil {
			return err
		}
		links, err := s.distributions(ctx, tx, a, q.ID, "")
		if err != nil {
			return err
		}
		for _, v := range links {
			out = append(out, v.FanoutLink)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) guardFanoutRule(ctx context.Context, tx *sql.Tx, a access.Subject, c api.RuleChange) error {
	if c.Action != "publish" || c.ID != "" || c.Revision != 0 || c.Spec.GraphID == "" {
		return access.ErrInvalid
	}
	var project string
	if err := s.Demand(ctx, tx, "engine.read", contract.Scope(c.Spec.GraphID)); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, "SELECT project_id FROM engine_graphs WHERE space_id=? AND id=?", a.Space, c.Spec.GraphID).Scan(&project); err != nil {
		return checked(err)
	}
	links, err := s.distributions(ctx, tx, a, project, c.Spec.GraphID)
	if err != nil {
		return err
	}
	if len(links) != 1 {
		return access.ErrDenied
	}
	v := links[0]
	if v.Rule == nil || !reflect.DeepEqual(c.Spec, *v.Rule) {
		return access.ErrConflict
	}
	if err = s.CheckProject(ctx, tx, a, v.project, false); err != nil {
		return err
	}
	_, err = s.CheckFanout(ctx, tx, a, api.FanoutSpec{ProjectID: v.project, Profile: v.profile, Routes: []api.FanoutRoute{v.route}}, v.Deploy)
	return err
}
