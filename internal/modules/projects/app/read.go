// Package app owns project workspaces. Links identify resources and
// constrain how they may be used. They never grant permissions themselves.
package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	catalog "github.com/Yui100901/matrestra/internal/modules/catalog/contract"
	"github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type Providers struct {
	MatchServices  func(context.Context, *sql.Tx, access.Subject, map[string]string, bool) (map[string]api.ProjectServiceMatch, error)
	ServerMembers  func(context.Context, *sql.Tx, access.Subject, api.ServerProjectQuery) ([]api.NodePlacement, error)
	ServerReleases func(context.Context, *sql.Tx, access.Subject, []api.ServerProject) error
	DeliveryCards  func(context.Context, *sql.Tx, access.Subject, []string) (map[string]*api.ProjectDeliveryCard, error)
	SettingUsers   func(context.Context, *sql.Tx, access.Subject, string) ([]api.SettingUse, error)
	Summaries      func(context.Context, *sql.Tx, string, []string, access.Filter) (map[string]api.Resource, error)
	Link, Unlink   func(context.Context, *sql.Tx, catalog.Link) error
	Facts          func(context.Context, *sql.Tx, string, api.Resource) (contract.Facts, error)
	Scenes         func(context.Context, *sql.Tx, string, []string) ([]contract.SceneUse, error)
	ProjectScenes  func(context.Context, *sql.Tx, string, string) ([]contract.SceneUse, error)
}

type Service struct {
	access.Runtime
	Providers
}

func Targets(ctx context.Context, tx *sql.Tx, space string) ([]module.Target, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,revision,id,'workspace','workspace',name FROM project_workspaces WHERE space_id=? AND retired=0
 UNION ALL SELECT r.id,r.revision,r.project_id,r.environment,r.target,'' FROM project_references r
 WHERE r.space_id=? ORDER BY 1`, space, space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []module.Target{}
	for rows.Next() {
		var v api.Object
		var name string
		if err := rows.Scan(&v.ID, &v.Revision, &v.Scope.Project, &v.Scope.Environment, &v.Scope.Node, &name); err != nil {
			return nil, err
		}
		v.Scope.Object = v.ID
		out = append(out, module.Target{Space: space, Object: v, DisplayName: name})
	}
	return out, rows.Err()
}

func (s *Service) Search(ctx context.Context, q api.ProjectQuery) (api.ProjectPage, error) {
	out := api.ProjectPage{Items: []api.Project{}}
	if q.Limit == 0 {
		q.Limit = 50
	}
	if q.Offset < 0 || q.Limit < 1 || q.Limit > 200 || len(q.Keyword) > 512 ||
		!slices.Contains([]string{"", "name", "name_desc", "updated"}, q.Order) ||
		!slices.Contains([]string{"", "configured", "empty", "abnormal"}, q.Filter) || q.Filter == "abnormal" && !q.Cards {
		return out, access.ErrInvalid
	}
	err := s.LocalRead(ctx, "projects.search", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := s.ScopeFilter(ctx, tx, "projects.read")
		if err != nil {
			return err
		}
		const collection = `SELECT id,name,revision,description,updated_at
 FROM project_workspaces w WHERE space_id=?1 AND retired=0
 AND (?2 IN ('','abnormal') OR EXISTS(SELECT 1 FROM project_environments e
   WHERE e.space_id=w.space_id AND e.project_id=w.id)=(?2='configured'))
 ORDER BY CASE WHEN ?3='updated' THEN updated_at END DESC,
          CASE WHEN ?3='name_desc' THEN name END DESC,
          CASE WHEN ?3 IN ('','name') THEN name END,id`
		rows, err := tx.QueryContext(ctx, collection, a.Space, q.Filter, q.Order)
		if err != nil {
			return err
		}
		defer rows.Close()
		keyword := strings.ToLower(strings.TrimSpace(q.Keyword))
		var ids []string
		abnormal := q.Filter == "abnormal"
		var candidates []api.Project
		terms := map[string]string{}
		add := func(p api.Project) {
			if out.Total >= q.Offset && len(out.Items) < q.Limit {
				if q.Cards {
					if p.Card == nil {
						p.Card = &api.ProjectCard{}
					}
					ids = append(ids, p.ID)
				}
				out.Items = append(out.Items, p)
			}
			out.Total++
		}
		for rows.Next() {
			var p api.Project
			var description string
			var updated int64
			if err := rows.Scan(&p.ID, &p.Name, &p.Revision, &description, &updated); err != nil {
				return err
			}
			if !allow(contract.Scope(p.ID)) {
				continue
			}
			if q.Cards {
				p.Description, p.UpdatedAt = description, updated
			}
			hit := strings.Contains(strings.ToLower(p.Name), keyword) || strings.Contains(strings.ToLower(p.ID), keyword)
			if !q.Cards || s.MatchServices == nil || keyword == "" && !abnormal {
				if hit && !abnormal {
					add(p)
				}
				continue
			}
			candidates = append(candidates, p)
			if !hit {
				terms[p.ID] = keyword
			} else if abnormal {
				terms[p.ID] = ""
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		// Match before slicing so service-only hits affect both ordering and
		// totals. A name hit can have any abnormal service. A service-only
		// search must match the very service reporting the problem.
		var matches map[string]api.ProjectServiceMatch
		if len(terms) > 0 {
			matches, err = s.MatchServices(ctx, tx, a, terms, abnormal)
			if err != nil {
				return err
			}
		}
		for _, p := range candidates {
			if _, need := terms[p.ID]; need {
				match, ok := matches[p.ID]
				if !ok {
					continue
				}
				p.Card = &api.ProjectCard{Match: &match}
			}
			add(p)
		}
		if len(ids) == 0 {
			return nil
		}
		return s.cards(ctx, tx, a, ids, out.Items)
	})
	if err != nil {
		return api.ProjectPage{}, err
	}
	return out, nil
}

// Environments share the workspace's read scope. Other domains independently
// narrow the already authorized page before returning any activity or totals.
func (s *Service) cards(ctx context.Context, tx *sql.Tx, a access.Subject, ids []string, items []api.Project) error {
	byID := make(map[string]*api.ProjectCard, len(items))
	for _, item := range items {
		byID[item.ID] = item.Card
	}
	for batch := range slices.Chunk(ids, 16) {
		args := make([]any, 17)
		args[0] = a.Space
		for i, id := range batch {
			args[i+1] = id
		}
		rows, err := tx.QueryContext(ctx, `SELECT project_id,count(*) FROM project_environments
 WHERE space_id=? AND project_id IN (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) GROUP BY project_id`, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id string
			var count int
			if err = rows.Scan(&id, &count); err != nil {
				rows.Close()
				return err
			}
			byID[id].Environments = count
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return err
		}
	}
	if s.DeliveryCards != nil {
		delivery, err := s.DeliveryCards(ctx, tx, a, ids)
		if err != nil {
			return err
		}
		for _, item := range items {
			item.Card.Delivery = delivery[item.ID]
		}
	}
	return nil
}

type link struct {
	ID, Project, Environment, Target, Entry, GroupsDigest string
	Revision, TargetRevision, Capability                  int64
	Fields                                                []string
}

func (l link) scope() api.Scope { return contract.Reference(l.Project, l.Environment, l.Target, l.ID) }
func (l link) key(space string) catalog.Link {
	return catalog.Link{Space: space, Owner: "projects", Kind: "reference", ID: l.ID, Target: l.Target, Revision: l.Revision}
}
func checked(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return access.ErrDenied
	}
	return err
}
func workspace(ctx context.Context, tx *sql.Tx, space, id string) (api.Project, error) {
	p := api.Project{ID: id}
	err := tx.QueryRowContext(ctx, "SELECT name,revision,description,updated_at FROM project_workspaces WHERE space_id=? AND id=? AND retired=0", space, id).Scan(&p.Name, &p.Revision, &p.Description, &p.UpdatedAt)
	return p, checked(err)
}

func environments(ctx context.Context, tx *sql.Tx, space, project string) ([]api.ProjectEnvironment, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id,name,revision FROM project_environments WHERE space_id=? AND project_id=? ORDER BY name,id", space, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.ProjectEnvironment{}
	for rows.Next() {
		var e api.ProjectEnvironment
		if err := rows.Scan(&e.ID, &e.Name, &e.Revision); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func links(ctx context.Context, tx *sql.Tx, space, project, id string) ([]link, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,project_id,environment,target,entry,groups_digest,revision,target_revision,capability,fields
 FROM project_references WHERE space_id=? AND project_id=? AND (?='' OR id=?) ORDER BY id`, space, project, id, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []link{}
	for rows.Next() {
		var l link
		var data []byte
		if err := rows.Scan(&l.ID, &l.Project, &l.Environment, &l.Target, &l.Entry, &l.GroupsDigest, &l.Revision, &l.TargetRevision, &l.Capability, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &l.Fields); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

var purposes = []string{"READ", "LOG", "SUBSCRIBE", "CONTROL", "AUTOMATE"}

func point(purpose string) string {
	if purpose == "READ" {
		return "projects.inspect"
	}
	return "projects." + strings.ToLower(purpose)
}

func (s *Service) Detail(ctx context.Context, ref api.ProjectRef) (api.ProjectDetail, error) {
	v := api.ProjectDetail{References: []api.ProjectLink{}}
	err := s.LocalRead(ctx, "projects.detail", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Demand(ctx, tx, "projects.read", contract.Scope(ref.ID)); err != nil {
			return err
		}
		var err error
		v.Project, err = workspace(ctx, tx, a.Space, ref.ID)
		if err != nil {
			return err
		}
		v.Environments, err = environments(ctx, tx, a.Space, ref.ID)
		if err != nil {
			return err
		}
		all, err := links(ctx, tx, a.Space, ref.ID, "")
		if err != nil || len(all) == 0 {
			return err
		}
		allow, err := s.ScopeFilter(ctx, tx, "catalog.read")
		if errors.Is(err, access.ErrDenied) {
			return nil
		}
		if err != nil {
			return err
		}
		ids := make([]string, 0, len(all))
		for _, l := range all {
			ids = append(ids, l.Target)
		}
		resources, err := s.Summaries(ctx, tx, a.Space, ids, allow)
		if err != nil {
			return err
		}
		filters := map[string]access.Filter{}
		for _, p := range purposes {
			f, err := s.ScopeFilter(ctx, tx, point(p))
			if err != nil && !errors.Is(err, access.ErrDenied) {
				return err
			}
			filters[p] = f
		}
		for _, l := range all {
			r, ok := resources[l.Target]
			if !ok {
				continue
			}
			if err := s.Bus.Require(ctx, tx, r.Owner); err != nil {
				if !errors.Is(err, work.ErrUnavailable) {
					return err
				}
				r.Historical = true
			}
			item := api.ProjectLink{ID: l.ID, Environment: l.Environment, Resource: r, Revision: l.Revision, Capability: l.Capability, Entry: l.Entry, Fields: l.Fields, Purposes: []string{}}
			if !r.Historical && r.Revision == l.TargetRevision {
				for _, p := range purposes {
					if f := filters[p]; f != nil && f(l.scope()) {
						item.Purposes = append(item.Purposes, p)
					}
				}
			}
			v.References = append(v.References, item)
		}
		return nil
	})
	return v, err
}

func (s *Service) CheckUse(ctx context.Context, in api.ProjectUse) error {
	return s.Run(ctx, "projects.check", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error { return s.RequireUse(ctx, tx, a, in) })
}

// RequireUse is a live guard for trusted adapters. Its return value is
// never an executable ticket. Providers must check their own action too.
func (s *Service) RequireUse(ctx context.Context, tx *sql.Tx, a access.Subject, in api.ProjectUse) error {
	if !slices.Contains(purposes, in.Purpose) || in.Reference == "" {
		return access.ErrInvalid
	}
	if _, err := workspace(ctx, tx, a.Space, in.ProjectID); err != nil {
		return err
	}
	items, err := links(ctx, tx, a.Space, in.ProjectID, in.Reference)
	if err != nil {
		return err
	}
	if len(items) != 1 {
		return access.ErrDenied
	}
	l := items[0]
	if l.Target != in.Target || l.Environment != in.Environment || l.Entry != in.Entry || !slices.Contains(l.Fields, in.Field) {
		return access.ErrDenied
	}
	if err := s.Background(ctx, tx, a, point(in.Purpose), l.scope()); err != nil {
		return err
	}
	resources, err := s.Summaries(ctx, tx, a.Space, []string{l.Target}, func(api.Scope) bool { return true })
	if err != nil {
		return err
	}
	r, ok := resources[l.Target]
	if !ok {
		return access.ErrDenied
	}
	if err := s.Background(ctx, tx, a, "catalog.read", r.Scope); err != nil {
		return err
	}
	if r.Revision != in.TargetRevision || l.TargetRevision != r.Revision || l.Capability != in.Capability {
		return access.ErrConflict
	}
	if err := s.Bus.Require(ctx, tx, r.Owner); err != nil {
		return access.ErrDenied
	}
	facts, err := s.Facts(ctx, tx, a.Space, r)
	if err != nil {
		return err
	}
	if facts.Capability != l.Capability || facts.GroupsDigest != l.GroupsDigest || !slices.Contains(facts.Fields, in.Field) {
		return access.ErrConflict
	}
	return nil
}

// Environment resolves a live environment within its owning workspace.
func Environment(ctx context.Context, tx *sql.Tx, space, project, id string) error {
	if _, err := workspace(ctx, tx, space, project); err != nil {
		return err
	}
	var found int
	return checked(tx.QueryRowContext(ctx, "SELECT 1 FROM project_environments WHERE space_id=? AND project_id=? AND id=?", space, project, id).Scan(&found))
}

// Workspace resolves only an active workspace in the caller's transaction.
func Workspace(ctx context.Context, tx *sql.Tx, space, id string) (api.Project, error) {
	return workspace(ctx, tx, space, id)
}
