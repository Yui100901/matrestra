package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func validTarget(v api.OpsSavedTarget) bool {
	valid := func(s string, n int) bool {
		return s != "" && strings.TrimSpace(s) == s && utf8.RuneCountInString(s) <= n && strings.IndexFunc(s, unicode.IsControl) < 0
	}
	if !valid(v.Name, 80) || len(v.Tags) > 32 || len(v.Tags)+len(v.Include) == 0 || len(v.Include)+len(v.Exclude) > 500 || len(v.Tags) == 0 && len(v.Exclude) > 0 {
		return false
	}
	seen := map[string]bool{}
	for _, tag := range v.Tags {
		k := strings.ToLower(tag)
		if !valid(tag, 48) || seen[k] {
			return false
		}
		seen[k] = true
	}
	clear(seen)
	for _, id := range slices.Concat(v.Include, v.Exclude) {
		if !domain.ID.MatchString(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

// Rules belong to one member and cannot confer permission. Hide the whole
// rule if an explicit reference is no longer visible; silently dropping an
// exclusion would accidentally broaden the next selection.
func (s *Service) savedTargets(ctx context.Context, tx *sql.Tx, a access.Subject, ops access.Filter) ([]api.OpsSavedTarget, error) {
	rows, err := tx.QueryContext(ctx, "SELECT rule,confirmed,confirmed_at FROM ops_saved_targets WHERE space_id=? AND member=? ORDER BY id", a.Space, a.Member)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []api.OpsSavedTarget
	var nodes access.Filter
	for rows.Next() {
		if nodes == nil {
			nodes, err = s.ScopeFilter(ctx, tx, "nodes.read")
			if errors.Is(err, access.ErrDenied) {
				return nil, nil
			}
			if err != nil {
				return nil, err
			}
		}
		var b, previous []byte
		var at int64
		if err := rows.Scan(&b, &previous, &at); err != nil {
			return nil, err
		}
		var v api.OpsSavedTarget
		if err := json.Unmarshal(b, &v); err != nil {
			return nil, err
		}
		blocked := slices.ContainsFunc(slices.Concat(v.Include, v.Exclude), func(id string) bool { return !nodes(scope(id)) || !ops(scope(id)) })
		if !blocked {
			if len(previous) > 0 {
				if err := json.Unmarshal(previous, &v.Confirmed); err != nil {
					return nil, err
				}
				v.ConfirmedAt = at
				if slices.ContainsFunc(v.Confirmed, func(id string) bool { return !nodes(scope(id)) || !ops(scope(id)) }) {
					v.Confirmed, v.ConfirmedAt, v.ComparisonUnavailable = nil, 0, true
				}
			}
			result = append(result, v)
		}
	}
	return result, rows.Err()
}

func (s *Service) SaveTarget(ctx context.Context, v api.OpsSavedTarget) (api.OpsSavedTarget, error) {
	v.Confirmed, v.ConfirmedAt, v.ComparisonUnavailable = nil, 0, false
	err := s.Run(ctx, "ops.target.save", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Bus.Require(ctx, tx, "ops"); err != nil {
			return access.ErrDenied
		}
		ops, err := s.ScopeFilter(ctx, tx, "ops.read")
		if err != nil {
			return err
		}
		nodes, err := s.ScopeFilter(ctx, tx, "nodes.read")
		if err != nil {
			return err
		}
		create := v.ID == ""
		if create {
			if v.Revision != 0 || v.Remove {
				return access.ErrInvalid
			}
			v.ID, err = access.CreationID(a, "ops.target.save", v.RequestID)
			if err != nil {
				return err
			}
			v.RequestID = ""
		} else if !domain.ID.MatchString(v.ID) || v.Revision < 1 || v.RequestID != "" {
			return access.ErrInvalid
		}

		var sqlResult sql.Result
		if v.Remove {
			v = api.OpsSavedTarget{OpsRef: v.OpsRef, Remove: true}
			sqlResult, err = tx.ExecContext(ctx, "DELETE FROM ops_saved_targets WHERE space_id=? AND member=? AND id=? AND revision=?", a.Space, a.Member, v.ID, v.Revision)
		} else {
			if !validTarget(v) {
				return access.ErrInvalid
			}
			if v.Include == nil {
				v.Include = []string{}
			}
			if v.Exclude == nil {
				v.Exclude = []string{}
			}
			if v.Tags == nil {
				v.Tags = []string{}
			}
			for _, id := range slices.Concat(v.Include, v.Exclude) {
				if !ops(scope(id)) || !nodes(scope(id)) {
					return access.ErrDenied
				}
				node, e := s.Resolve(ctx, tx, a.Space, id)
				if e != nil || node.Kind != "server" || node.ID != id || node.Retired {
					return access.ErrDenied
				}
			}
			v.Revision++
			raw, e := json.Marshal(v)
			if e != nil {
				return e
			}
			if create {
				sqlResult, err = tx.ExecContext(ctx, "INSERT INTO ops_saved_targets(space_id,member,id,revision,rule) VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING", a.Space, a.Member, v.ID, v.Revision, raw)
			} else {
				sqlResult, err = tx.ExecContext(ctx, "UPDATE ops_saved_targets SET revision=?,rule=? WHERE space_id=? AND member=? AND id=? AND revision=?", v.Revision, raw, a.Space, a.Member, v.ID, v.Revision-1)
			}
		}
		if err != nil {
			return err
		}
		if n, e := sqlResult.RowsAffected(); e != nil {
			return e
		} else if n != 1 {
			return access.ErrConflict
		}
		action := "ops.target.save"
		if v.Remove {
			action = "ops.target.remove"
		}
		return s.Audit(ctx, tx, a, action, v.ID)
	})
	if err != nil {
		return api.OpsSavedTarget{}, err
	}
	return v, nil
}
