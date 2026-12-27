package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func criteria(ctx context.Context, tx *sql.Tx, space string, conditions []api.CatalogValue) (map[string]string, error) {
	if len(conditions) == 0 {
		return nil, nil
	}
	d, err := schema(ctx, tx, space)
	if err != nil {
		return nil, err
	}
	return values(d.Fields, conditions, false)
}

// Evaluate only after checking the resource scope, before counting, paging
// or exporting. Every chosen field must match a value on this same object.
func matches(raw string, conditions map[string]string) (bool, error) {
	if raw == "" {
		return false, nil
	}
	var profile []api.CatalogValue
	if err := json.Unmarshal([]byte(raw), &profile); err != nil {
		return false, err
	}
	actual := make(map[string]string, len(profile))
	for _, v := range profile {
		actual[v.Field] = v.Value
	}
	for k, want := range conditions {
		if actual[k] != want {
			return false, nil
		}
	}
	return true, nil
}

func (s *Service) Views(ctx context.Context) ([]api.CatalogView, error) {
	out := []api.CatalogView{}
	err := s.Run(ctx, "catalog.views", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.ScopeFilter(ctx, tx, "catalog.read"); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id,revision,name,criteria FROM catalog_views
 WHERE space_id=? AND member_id=? ORDER BY name,id`, a.Space, a.Member)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v api.CatalogView
			var data string
			if err := rows.Scan(&v.ID, &v.Revision, &v.Name, &data); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(data), &v.Query); err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) SaveView(ctx context.Context, in api.CatalogView) (api.CatalogView, error) {
	var out api.CatalogView
	err := s.Run(ctx, "catalog.view_save", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.ScopeFilter(ctx, tx, "catalog.read"); err != nil {
			return err
		}
		q := in.Query
		q.Keyword = strings.TrimSpace(q.Keyword)
		if !label(in.Name, 48) || q.ID != "" || q.IncludeRetired || q.Offset != 0 || q.Limit != 0 ||
			q.Kind != "" && !valid(q.Kind) || q.Keyword != "" && !label(q.Keyword, 128) {
			return access.ErrInvalid
		}
		canonical, err := criteria(ctx, tx, a.Space, q.Conditions)
		if err != nil {
			return err
		}
		q.Conditions = append([]api.CatalogValue(nil), q.Conditions...)
		for i, c := range q.Conditions {
			q.Conditions[i].Value = canonical[c.Field]
		}
		data, err := json.Marshal(q)
		if err != nil {
			return err
		}
		var count, duplicates int
		if err := tx.QueryRowContext(ctx, `SELECT count(*),count(CASE WHEN name=? AND id<>? THEN 1 END)
 FROM catalog_views WHERE space_id=? AND member_id=?`, in.Name, in.ID, a.Space, a.Member).Scan(&count, &duplicates); err != nil {
			return err
		}
		if duplicates != 0 {
			return access.ErrConflict
		}
		if in.ID == "" {
			if in.Revision != 0 || count >= 40 {
				return access.ErrInvalid
			}
			in.ID = rand.Text()
			_, err = tx.ExecContext(ctx, "INSERT INTO catalog_views(space_id,member_id,id,revision,name,criteria) VALUES(?,?,?,1,?,?)", a.Space, a.Member, in.ID, in.Name, string(data))
		} else {
			if err = ownedView(ctx, tx, a, api.CatalogViewRef{ID: in.ID, Revision: in.Revision}); err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, "UPDATE catalog_views SET name=?,criteria=?,revision=revision+1 WHERE space_id=? AND member_id=? AND id=?", in.Name, string(data), a.Space, a.Member, in.ID)
		}
		if err != nil {
			return err
		}
		out = api.CatalogView{ID: in.ID, Name: in.Name, Revision: in.Revision + 1, Query: q}
		return s.Audit(ctx, tx, a, "catalog.view_save", in.ID)
	})
	if err != nil {
		return api.CatalogView{}, err
	}
	return out, nil
}

func ownedView(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.CatalogViewRef) error {
	if !valid(ref.ID) || ref.Revision < 1 {
		return access.ErrInvalid
	}
	var revision int64
	err := tx.QueryRowContext(ctx, "SELECT revision FROM catalog_views WHERE space_id=? AND member_id=? AND id=?", a.Space, a.Member, ref.ID).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return access.ErrDenied
	}
	if err != nil {
		return err
	}
	if revision != ref.Revision {
		return access.ErrConflict
	}
	return nil
}

func (s *Service) RemoveView(ctx context.Context, ref api.CatalogViewRef) error {
	return s.Run(ctx, "catalog.view_remove", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.ScopeFilter(ctx, tx, "catalog.read"); err != nil {
			return err
		}
		if err := ownedView(ctx, tx, a, ref); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM catalog_views WHERE space_id=? AND member_id=? AND id=?", a.Space, a.Member, ref.ID); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "catalog.view_remove", ref.ID)
	})
}
