package app

import (
	"context"
	"database/sql"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// ServerProjects starts from the user's live server or group, never an
// arbitrary list from the browser. Match the read scopes in Detail and
// RelatedProjects. The optional delivery owner narrows this page further.
func (s *Service) ServerProjects(ctx context.Context, in api.ServerProjectQuery) (api.ServerProjectPage, error) {
	out := api.ServerProjectPage{Items: []api.ServerProject{}}
	if in.Offset < 0 || len(in.Keyword) > 256 || (in.ServerID == "") == (in.GroupID == "") || in.Revision < 1 {
		return out, access.ErrInvalid
	}
	err := s.LocalRead(ctx, "projects.servers", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if s.ServerMembers == nil || s.Summaries == nil {
			return access.ErrDenied
		}
		members, err := s.ServerMembers(ctx, tx, a, in)
		if err != nil {
			return err
		}
		visible, err := s.ScopeFilter(ctx, tx, "projects.read")
		if err != nil {
			return err
		}
		catalog, err := s.ScopeFilter(ctx, tx, "catalog.read")
		if err != nil {
			return err
		}
		ids := make([]string, len(members))
		for i, m := range members {
			ids[i] = m.ID
		}
		resources, err := s.Summaries(ctx, tx, a.Space, ids, catalog)
		if err != nil {
			return err
		}
		servers := map[string]string{}
		for _, m := range members {
			if r, ok := resources[m.ID]; ok && r.Owner == "nodes" && r.Kind == "server" && !r.Historical && !r.Retired && r.Revision == m.Revision {
				servers[m.ID] = r.Name
			}
		}
		if len(servers) == 0 {
			return nil
		}
		if err := serverReferences(ctx, tx, a.Space, servers, visible, in, &out); err != nil {
			return err
		}
		if s.ServerReleases != nil && len(out.Items) > 0 {
			return s.ServerReleases(ctx, tx, a, out.Items)
		}
		return nil
	})
	if err != nil {
		return api.ServerProjectPage{}, err
	}
	return out, nil
}

// Multiple capability links can identify the same server in one
// environment. Count it once. Hidden items never affect page boundaries.
func serverReferences(ctx context.Context, tx *sql.Tx, space string, servers map[string]string, visible access.Filter, in api.ServerProjectQuery, out *api.ServerProjectPage) error {
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT p.id,p.name,e.id,e.name,r.target
 FROM project_references r JOIN project_workspaces p ON p.space_id=r.space_id AND p.id=r.project_id
 JOIN project_environments e ON e.space_id=p.space_id AND e.project_id=p.id AND e.id=r.environment
 WHERE r.space_id=? AND p.retired=0 AND (?='' OR r.target=?) ORDER BY p.name,p.id,e.name,e.id,r.target`, space, in.ServerID, in.ServerID)
	if err != nil {
		return err
	}
	defer rows.Close()
	term := strings.ToLower(strings.TrimSpace(in.Keyword))
	for rows.Next() {
		var v api.ServerProject
		if err = rows.Scan(&v.ProjectID, &v.Project, &v.EnvironmentID, &v.Environment, &v.ServerID); err != nil {
			return err
		}
		name, ok := servers[v.ServerID]
		if !ok || !visible(contract.Scope(v.ProjectID)) {
			continue
		}
		v.Server = name
		if term != "" && !strings.Contains(strings.ToLower(strings.Join([]string{v.Project, v.Environment, v.Server}, "\n")), term) {
			continue
		}
		if in.Offset > 0 {
			in.Offset--
			continue
		}
		if len(out.Items) == 20 {
			out.More = true
			break
		}
		out.Items = append(out.Items, v)
	}
	return rows.Err()
}
