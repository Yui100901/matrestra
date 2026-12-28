package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// MatchServices returns just one navigation hint per matching project.
// The caller controls project ordering and pagination. Neither a profile
// address nor a machine reference needs to leave this read transaction.
func (s *Service) MatchServices(ctx context.Context, tx *sql.Tx, a access.Subject, terms map[string]string, abnormal bool) (map[string]api.ProjectServiceMatch, error) {
	if len(terms) == 0 || s.Bus.Require(ctx, tx, "delivery") != nil {
		return nil, nil
	}
	var ids []string
	for id := range terms {
		ids = append(ids, id)
	}
	for _, permission := range []string{"projects.read", "delivery.read", "delivery.artifacts"} {
		can, err := s.ScopeFilter(ctx, tx, permission)
		if errors.Is(err, access.ErrDenied) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		ids = slices.DeleteFunc(ids, func(id string) bool { return !can(projects.Scope(id)) })
	}
	out := map[string]api.ProjectServiceMatch{}
	for batch := range slices.Chunk(ids, 16) {
		args := make([]any, 17)
		args[0] = a.Space
		for i, id := range batch {
			args[i+1] = id
		}
		if err := s.matchBatch(ctx, tx, a, args, terms, abnormal, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func serviceHit(term, alias, name string, p serviceProfile) bool {
	has := func(v string) bool { return strings.Contains(strings.ToLower(v), term) }
	return has(alias) || has(name) || slices.ContainsFunc(p.Tags, has) || slices.ContainsFunc(p.Addresses, func(v api.ProjectServiceAddress) bool { return has(v.Name) || has(v.URL) })
}

func (s *Service) matchBatch(ctx context.Context, tx *sql.Tx, a access.Subject, args []any, terms map[string]string, abnormal bool, out map[string]api.ProjectServiceMatch) error {
	rows, err := tx.QueryContext(ctx, `SELECT project_id,service,name,profile FROM delivery_services
 WHERE space_id=? AND project_id IN (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) AND removed=0 ORDER BY project_id,name,service`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	type key struct{ project, service string }
	names := map[key]string{}
	matched := map[key]bool{}
	for rows.Next() {
		var k key
		var name string
		var raw []byte
		if err := rows.Scan(&k.project, &k.service, &name, &raw); err != nil {
			return err
		}
		var p serviceProfile
		if err := json.Unmarshal(raw, &p); err != nil {
			return err
		}
		names[k] = name
		if serviceHit(terms[k.project], k.service, name, p) {
			matched[k] = true
			if !abnormal && out[k.project].Service == "" {
				out[k.project] = api.ProjectServiceMatch{Service: k.service, Name: name}
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if s.Use == nil {
		return nil
	}
	// Instances can predate registration of a separate service profile.
	// Gate their names and release status by the current machine grants.
	targets, err := tx.QueryContext(ctx, `SELECT project_id,id,snapshot FROM delivery_targets t
 WHERE space_id=? AND project_id IN (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) AND removed=0
 AND revision=(SELECT max(revision) FROM delivery_targets WHERE space_id=t.space_id AND id=t.id)
 ORDER BY project_id,id`, args...)
	if err != nil {
		return err
	}
	defer targets.Close()
	visible := map[string][]api.DeployTarget{}
	for targets.Next() {
		var project, id string
		var raw []byte
		if err := targets.Scan(&project, &id, &raw); err != nil {
			return err
		}
		if out[project].Service != "" {
			continue
		}
		var v destination
		if err := json.Unmarshal(raw, &v); err != nil {
			return err
		}
		t := v.Target
		k := key{project, t.Service}
		if t.ProjectID != project || t.ID != id || t.Machine.ProjectID != project || t.Remove ||
			!matched[k] && !serviceHit(terms[project], t.Service, t.Name, serviceProfile{}) ||
			s.Use(ctx, tx, a, t.Machine) != nil {
			continue
		}
		if names[k] == "" {
			names[k] = t.Name
		}
		if !abnormal {
			out[project] = api.ProjectServiceMatch{Service: t.Service, Name: names[k]}
			continue
		}
		visible[project] = append(visible[project], t)
	}
	if err := targets.Err(); err != nil {
		return err
	}
	for project, list := range visible {
		releases, err := s.serviceReleases(ctx, tx, a, api.DeployTargetsQuery{ID: project}, list)
		if err != nil {
			return err
		}
		for i, r := range releases {
			if issue := releaseIssue(r); issue != "" {
				alias := list[i].Service
				out[project] = api.ProjectServiceMatch{Service: alias, Name: names[key{project, alias}], Issue: issue}
				break
			}
		}
	}
	return nil
}

func releaseIssue(r api.ServiceRelease) string {
	if r.Latest != nil {
		switch r.Latest.Status {
		case "failed", "timeout", "review":
			return r.Latest.Status
		}
	}
	if r.Active != nil && (r.Active.Health == "failed" || r.Active.Health == "unknown") {
		return "health_" + r.Active.Health
	}
	return ""
}
