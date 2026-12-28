package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Only the project_settings key is shared. Set identifiers never appear in
// project_environments and cannot be used as a service or deployment target.
const setPrefix = "set:"

func layerKey(v api.SettingScope) string {
	if v.SetID != "" {
		return setPrefix + v.SetID
	}
	return v.Environment
}

const variableSetSelect = `SELECT s.id,s.project_id,s.name,s.description,s.revision,s.archived,
 (SELECT count(*) FROM project_settings v WHERE v.space_id=s.space_id AND v.project_id=s.project_id AND v.environment='set:'||s.id AND v.active=1)
 FROM project_variable_sets s WHERE s.space_id=?1 AND s.project_id=?2 AND (?3='' OR s.id=?3)
 ORDER BY s.archived,s.name COLLATE NOCASE,s.id`

func readVariableSet(row interface{ Scan(...any) error }) (api.VariableSet, error) {
	var v api.VariableSet
	err := row.Scan(&v.ID, &v.ProjectID, &v.Name, &v.Description, &v.Revision, &v.Archived, &v.Count)
	return v, checked(err)
}

func lookupSet(ctx context.Context, tx *sql.Tx, space, project, id string) (api.VariableSet, error) {
	if id == "" {
		return api.VariableSet{}, access.ErrInvalid
	}
	return readVariableSet(tx.QueryRowContext(ctx, variableSetSelect, space, project, id))
}

func (s *Service) VariableSets(ctx context.Context, ref api.ProjectRef) (api.VariableSets, error) {
	out := api.VariableSets{Items: []api.VariableSet{}}
	err := s.LocalRead(ctx, "projects.variable_sets", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if ref.ID == "" {
			return access.ErrInvalid
		}
		scope := api.SettingScope{ProjectID: ref.ID}
		if err := s.settingScope(ctx, tx, a, scope, false); err != nil {
			return err
		}
		if err := s.settingScope(ctx, tx, a, scope, true); err == nil {
			out.Editable = true
		} else if !errors.Is(err, access.ErrDenied) {
			return err
		}
		rows, err := tx.QueryContext(ctx, variableSetSelect, a.Space, ref.ID, "")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := readVariableSet(rows)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, v)
		}
		return rows.Err()
	})
	if err != nil {
		return api.VariableSets{}, err
	}
	return out, nil
}

func (s *Service) ChangeVariableSet(ctx context.Context, in api.VariableSetChange) (api.VariableSet, error) {
	var out api.VariableSet
	err := s.Run(ctx, "projects.variable_set_apply", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if in.ProjectID == "" {
			return access.ErrInvalid
		}
		if err := s.settingScope(ctx, tx, a, api.SettingScope{ProjectID: in.ProjectID}, true); err != nil {
			return err
		}
		if in.Action == "create" || in.Action == "edit" {
			if !ordinary(in.Name, 80) || strings.ContainsAny(in.Name, "\r\n\t") || in.Description != "" && !ordinary(in.Description, 500) {
				return access.ErrInvalid
			}
		} else if in.Name != "" || in.Description != "" {
			return access.ErrInvalid
		}
		var result sql.Result
		var err error
		id := in.ID
		switch in.Action {
		case "create":
			if id != "" || in.Revision != 0 {
				return access.ErrInvalid
			}
			id = rand.Text()
			result, err = tx.ExecContext(ctx, `INSERT INTO project_variable_sets(space_id,project_id,id,name,description,revision,archived)
 VALUES(?,?,?,?,?,1,0) ON CONFLICT DO NOTHING`, a.Space, in.ProjectID, id, in.Name, in.Description)
		case "edit", "archive", "restore":
			v, e := lookupSet(ctx, tx, a.Space, in.ProjectID, id)
			if e != nil {
				return e
			}
			if v.Revision != in.Revision || v.Archived != (in.Action == "restore") {
				return access.ErrConflict
			}
			if in.Action == "edit" {
				if in.Name == v.Name && in.Description == v.Description {
					out = v
					return nil
				}
				v.Name, v.Description = in.Name, in.Description
			}
			result, err = tx.ExecContext(ctx, `UPDATE OR IGNORE project_variable_sets SET name=?,description=?,archived=?,revision=revision+1
 WHERE space_id=? AND project_id=? AND id=? AND revision=?`, v.Name, v.Description, in.Action == "archive", a.Space, in.ProjectID, id, in.Revision)
		default:
			return access.ErrInvalid
		}
		if err != nil {
			return err
		}
		if n, e := result.RowsAffected(); e != nil || n != 1 {
			return access.ErrConflict
		}
		out, err = lookupSet(ctx, tx, a.Space, in.ProjectID, id)
		if err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "projects.variable_set_"+in.Action, out.ID+"."+strconv.FormatInt(out.Revision, 10))
	})
	if err != nil {
		return api.VariableSet{}, err
	}
	return out, nil
}

// Advance exactly once per accepted command, including a batch import.
func advanceSet(ctx context.Context, tx *sql.Tx, space string, scope api.SettingScope, revision int64) error {
	if scope.SetID == "" {
		return nil
	}
	result, err := tx.ExecContext(ctx, `UPDATE project_variable_sets SET revision=revision+1
 WHERE space_id=? AND project_id=? AND id=? AND archived=0 AND revision=?`, space, scope.ProjectID, scope.SetID, revision)
	if err != nil {
		return err
	}
	if n, e := result.RowsAffected(); e != nil || n != 1 {
		return access.ErrConflict
	}
	return nil
}
