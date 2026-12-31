package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func matchesServiceTerm(term, name, id string, p serviceProfile) bool {
	has := func(v string) bool { return strings.Contains(strings.ToLower(v), term) }
	return term == "" || has(name) || has(id) || slices.ContainsFunc(p.Tags, has) ||
		slices.ContainsFunc(p.Addresses, func(a api.ProjectServiceAddress) bool { return has(a.Name) || has(a.URL) })
}

// ProjectMatches reads active services once per search. Only the first name,
// directory key and count cross back to the project collection. The supplied
// predicate checks an existing observation, never a live network target.
func (s *Service) ProjectMatches(ctx context.Context, tx *sql.Tx, a access.Subject, q projects.ServiceQuery, unhealthy func(string) bool) (map[string]*api.ProjectServiceMatch, error) {
	if len(q.Projects) == 0 || q.Unhealthy && unhealthy == nil || s.Bus.Require(ctx, tx, "delivery") != nil {
		return nil, nil
	}
	allow, err := s.cardAccess(ctx, tx, "projects.read", "delivery.read", "delivery.artifacts")
	if err != nil {
		return nil, err
	}
	visible := make(map[string]bool)
	for id, direct := range q.Projects {
		scope := projects.Scope(id)
		if allow["projects.read"](scope) && allow["delivery.read"](scope) && allow["delivery.artifacts"](scope) {
			visible[id] = direct
		}
	}
	if len(visible) == 0 {
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT project_id,service,name,profile FROM delivery_services
 WHERE space_id=? AND removed=0 ORDER BY project_id,name,service`, a.Space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*api.ProjectServiceMatch{}
	for rows.Next() {
		var id, service, name string
		var raw []byte
		if err := rows.Scan(&id, &service, &name, &raw); err != nil {
			return nil, err
		}
		direct, ok := visible[id]
		if !ok {
			continue
		}
		var profile serviceProfile
		if err := json.Unmarshal(raw, &profile); err != nil {
			return nil, err
		}
		if !(q.Unhealthy && direct) && !matchesServiceTerm(q.Keyword, name, service, profile) {
			continue
		}
		if q.Unhealthy && !slices.ContainsFunc(profile.Addresses, func(v api.ProjectServiceAddress) bool { return unhealthy(v.URL) }) {
			continue
		}
		if out[id] == nil {
			out[id] = &api.ProjectServiceMatch{Service: service, Name: name}
		}
		out[id].Count++
	}
	return out, rows.Err()
}
