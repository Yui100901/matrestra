package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Authorize before forming filter choices, totals or favorites. A personal
// star is a preference and can never be used as a grant to the project.
func (s *Service) Portal(ctx context.Context, q api.PortalQuery) (api.PortalPage, error) {
	out := api.PortalPage{Items: []api.PortalService{}, Tags: []string{}, Projects: []api.PortalOption{}}
	if q.Offset < 0 || utf8.RuneCountInString(q.Search) > 200 {
		return out, access.ErrInvalid
	}
	term := strings.ToLower(strings.TrimSpace(q.Search))
	limit := 12
	if q.Favorites {
		limit = 6
	}
	err := s.Run(ctx, "delivery.service_portal", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Bus.Require(ctx, tx, "delivery"); err != nil {
			return access.ErrDenied
		}
		rows, err := tx.QueryContext(ctx, `SELECT d.project_id,d.service,d.revision,d.name,d.profile,f.service IS NOT NULL
 FROM delivery_services d LEFT JOIN delivery_service_favorites f
 ON f.space_id=d.space_id AND f.member_id=? AND f.project_id=d.project_id AND f.service=d.service
 WHERE d.space_id=? AND d.removed=0 ORDER BY d.name,d.project_id,d.service`, a.Member, a.Space)
		if err != nil {
			return err
		}
		defer rows.Close()
		names := map[string]string{}
		tags := map[string]bool{}
		visible := map[string]bool{}
		for rows.Next() {
			v := api.PortalService{Tags: []string{}}
			var raw []byte
			if err := rows.Scan(&v.ProjectID, &v.Service, &v.Revision, &v.Name, &raw, &v.Favorite); err != nil {
				return err
			}
			name, checked := names[v.ProjectID]
			if !checked {
				p, err := s.authorize(ctx, tx, a, v.ProjectID, "delivery.artifacts")
				if err != nil && !errors.Is(err, access.ErrDenied) && !errors.Is(err, access.ErrConflict) {
					return err
				}
				if err == nil && !p.Retired {
					name = p.Name
				}
				names[v.ProjectID] = name
			}
			if name == "" {
				continue
			}
			var profile serviceProfile
			if err := json.Unmarshal(raw, &profile); err != nil {
				return err
			}
			if len(profile.Addresses) == 0 {
				continue
			}
			if !visible[v.ProjectID] {
				visible[v.ProjectID] = true
				out.Projects = append(out.Projects, api.PortalOption{ID: v.ProjectID, Name: name})
			}
			for _, tag := range profile.Tags {
				tags[tag] = true
			}
			if q.Favorites && !v.Favorite || q.ProjectID != "" && q.ProjectID != v.ProjectID || q.Tag != "" && !slices.Contains(profile.Tags, q.Tag) {
				continue
			}
			if term != "" {
				has := func(s string) bool { return strings.Contains(strings.ToLower(s), term) }
				if !has(name) && !has(v.Name) && !has(v.Service) && !slices.ContainsFunc(profile.Tags, has) && !slices.ContainsFunc(profile.Addresses, func(a api.ProjectServiceAddress) bool { return has(a.Name) || has(a.URL) }) {
					continue
				}
			}
			out.Total++
			if out.Total <= q.Offset || len(out.Items) >= limit {
				continue
			}
			v.ProjectName = name
			v.Addresses = profile.Addresses
			v.Tags = append(v.Tags, profile.Tags...)
			out.Items = append(out.Items, v)
		}
		for tag := range tags {
			out.Tags = append(out.Tags, tag)
		}
		slices.Sort(out.Tags)
		sort.SliceStable(out.Projects, func(i, j int) bool { return out.Projects[i].Name < out.Projects[j].Name })
		return rows.Err()
	})
	if err != nil {
		return api.PortalPage{}, err
	}
	return out, nil
}

func (s *Service) Favorite(ctx context.Context, v api.PortalFavorite) (api.PortalFavorite, error) {
	err := s.Run(ctx, "delivery.service_favorite", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if !domain.Alias(v.Service) || v.Revision <= 0 {
			return access.ErrInvalid
		}
		p, err := s.authorize(ctx, tx, a, v.ProjectID, "delivery.artifacts")
		if err != nil {
			return err
		}
		if p.Retired {
			return access.ErrConflict
		}
		var ok bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM delivery_services
 WHERE space_id=? AND project_id=? AND service=? AND revision=? AND removed=0 AND json_array_length(profile,'$.addresses')>0)`, a.Space, v.ProjectID, v.Service, v.Revision).Scan(&ok)
		if err != nil {
			return err
		}
		if !ok {
			return access.ErrConflict
		}
		if v.Favorite {
			_, err = tx.ExecContext(ctx, "INSERT INTO delivery_service_favorites(space_id,member_id,project_id,service) VALUES(?,?,?,?) ON CONFLICT DO NOTHING", a.Space, a.Member, v.ProjectID, v.Service)
		} else {
			_, err = tx.ExecContext(ctx, "DELETE FROM delivery_service_favorites WHERE space_id=? AND member_id=? AND project_id=? AND service=?", a.Space, a.Member, v.ProjectID, v.Service)
		}
		if err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "delivery.service_favorite", v.ProjectID+"."+v.Service)
	})
	if err != nil {
		return api.PortalFavorite{}, err
	}
	return v, nil
}
