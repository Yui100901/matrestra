package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Space defaults and project settings use separate grants. A project-only
// reader may read project values without discovering hidden defaults.
func (s *Service) settingScope(ctx context.Context, tx *sql.Tx, a access.Subject, scope api.SettingScope, write bool) error {
	if strings.HasPrefix(scope.Environment, setPrefix) || scope.SetID != "" && (scope.Environment != "" || scope.ProjectID == "") {
		return access.ErrInvalid
	}
	if scope.ProjectID == "" {
		if scope.Environment != "" {
			return access.ErrInvalid
		}
		if err := s.BackgroundSpace(ctx, tx, a, "projects.defaults"); err != nil {
			return err
		}
		if write {
			return s.BackgroundSpace(ctx, tx, a, "projects.defaults_edit")
		}
		return nil
	}
	if scope.Environment != "" {
		if err := Environment(ctx, tx, a.Space, scope.ProjectID, scope.Environment); err != nil {
			return err
		}
	} else if _, err := workspace(ctx, tx, a.Space, scope.ProjectID); err != nil {
		return err
	}
	for _, p := range []string{"projects.read", "projects.settings"} {
		if err := s.Background(ctx, tx, a, p, contract.Scope(scope.ProjectID)); err != nil {
			return err
		}
	}
	if scope.SetID != "" {
		v, err := lookupSet(ctx, tx, a.Space, scope.ProjectID, scope.SetID)
		if err != nil {
			return err
		}
		if write && v.Archived {
			return access.ErrDenied
		}
	}
	if write {
		return s.Background(ctx, tx, a, "projects.settings_edit", contract.Scope(scope.ProjectID))
	}
	return nil
}

const settingSelect = `SELECT d.id,d.project_id,d.environment,d.name,d.kind,v.version,v.value,
 COALESCE(v.source_id,''),COALESCE(v.source_version,0),v.changes,v.member_id,v.at
 FROM project_settings d JOIN project_setting_versions v ON v.space_id=d.space_id AND v.id=d.id
 WHERE d.space_id=?1`

func readSetting(row interface{ Scan(...any) error }) (api.Setting, error) {
	var v api.Setting
	var ref api.SettingRef
	if err := row.Scan(&v.ID, &v.ProjectID, &v.Environment, &v.Name, &v.Kind, &v.Version, &v.Value, &ref.ID, &ref.Version, &v.Change, &v.Member, &v.At); err != nil {
		return api.Setting{}, checked(err)
	}
	if id, ok := strings.CutPrefix(v.Environment, setPrefix); ok {
		v.SetID = id
		v.Environment = ""
	}
	if ref.ID != "" {
		v.Source = &ref
	}
	return v, nil
}

func versionOf(ctx context.Context, tx *sql.Tx, space string, ref api.SettingRef) (api.Setting, error) {
	const query = settingSelect + " AND d.id=?2 AND v.version=?3"
	return readSetting(tx.QueryRowContext(ctx, query, space, ref.ID, ref.Version))
}

// ResolveSetting is also used by hosts assembling the graph engine. An
// opaque id and version are not authority, even for a queued operation.
func (s *Service) ResolveSetting(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.SettingRef) (api.Setting, error) {
	if err := s.Bus.Require(ctx, tx, "projects"); err != nil {
		return api.Setting{}, access.ErrDenied
	}
	v, err := versionOf(ctx, tx, a.Space, ref)
	if err != nil {
		return api.Setting{}, err
	}
	if err := s.settingScope(ctx, tx, a, v.SettingScope, false); err != nil {
		return api.Setting{}, err
	}
	return v, nil
}

// Each layer may override only an identical type. A name resolves exactly
// once, at the nearest authorized layer.
func (s *Service) effective(ctx context.Context, tx *sql.Tx, a access.Subject, scope api.SettingScope, name string) ([]api.Setting, error) {
	defaults := true
	if scope.ProjectID != "" {
		if err := s.BackgroundSpace(ctx, tx, a, "projects.defaults"); errors.Is(err, access.ErrDenied) {
			defaults = false
		} else if err != nil {
			return nil, err
		}
	}
	const query = settingSelect + ` AND d.active=1 AND v.version=d.version AND (?4='' OR d.name=?4)
 AND ((d.project_id=?2 AND (d.environment='' OR d.environment=?3)) OR (?5 AND d.project_id=''))
 ORDER BY d.name,(d.environment<>'') DESC,(d.project_id<>'') DESC`
	rows, err := tx.QueryContext(ctx, query, a.Space, scope.ProjectID, layerKey(scope), name, defaults)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.Setting{}
	for rows.Next() {
		v, err := readSetting(rows)
		if err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].Name != v.Name {
			out = append(out, v)
		}
	}
	return out, rows.Err()
}

func (s *Service) Settings(ctx context.Context, scope api.SettingScope) (api.SettingsPage, error) {
	var out api.SettingsPage
	err := s.Run(ctx, "projects.settings", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.settingScope(ctx, tx, a, scope, false); err != nil {
			return err
		}
		if err := s.settingScope(ctx, tx, a, scope, true); err == nil {
			out.Editable = true
		} else if !errors.Is(err, access.ErrDenied) {
			return err
		}
		var err error
		if scope.SetID != "" {
			v, err := lookupSet(ctx, tx, a.Space, scope.ProjectID, scope.SetID)
			if err != nil {
				return err
			}
			out.Set = &v
		}
		out.Values, err = s.effective(ctx, tx, a, scope, "")
		return err
	})
	if err != nil {
		return api.SettingsPage{}, err
	}
	return out, nil
}

func (s *Service) settingUsers(ctx context.Context, tx *sql.Tx, a access.Subject, id string) ([]api.SettingUse, error) {
	rows, err := tx.QueryContext(ctx, `SELECT d.id,d.name,d.version,v.source_version FROM project_settings d
 JOIN project_setting_versions v ON v.space_id=d.space_id AND v.id=d.id AND v.version=d.version
 WHERE d.space_id=? AND d.active=1 AND v.source_id=? ORDER BY d.name,d.id`, a.Space, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.SettingUse{}
	for rows.Next() {
		v := api.SettingUse{Kind: "setting"}
		if err := rows.Scan(&v.ID, &v.Name, &v.Version, &v.Pinned); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if s.SettingUsers != nil {
		extra, err := s.SettingUsers(ctx, tx, a, id)
		if err != nil {
			return nil, err
		}
		out = append(out, extra...)
	}
	slices.SortStableFunc(out, func(a, b api.SettingUse) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// SettingPins compares exact references, never other overrides of the same
// name. Missing versions and unreadable owners both yield no matching item.
func (s *Service) SettingPins(ctx context.Context, q api.SettingPinQuery) (api.SettingPins, error) {
	out := api.SettingPins{Items: []api.SettingPin{}}
	err := s.Run(ctx, "projects.setting_pins", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if len(q.Refs) == 0 || len(q.Refs) > 32 {
			return access.ErrInvalid
		}
		seen := map[api.SettingRef]bool{}
		for _, ref := range q.Refs {
			if len(ref.ID) > 128 || ref.ID == "" || ref.Version < 1 {
				return access.ErrInvalid
			}
			if seen[ref] {
				continue
			}
			seen[ref] = true
			v, err := s.ResolveSetting(ctx, tx, a, ref)
			if errors.Is(err, access.ErrDenied) {
				continue
			}
			if err != nil {
				return err
			}
			p := api.SettingPin{SettingRef: ref, Name: v.Name, Kind: v.Kind, Value: v.Value}
			err = tx.QueryRowContext(ctx, `SELECT d.version,n.value,COALESCE(w.name,''),COALESCE(e.name,'变量集合 · '||c.name,'')
 FROM project_settings d JOIN project_setting_versions n ON n.space_id=d.space_id AND n.id=d.id AND n.version=d.version
 LEFT JOIN project_workspaces w ON w.space_id=d.space_id AND w.id=d.project_id
 LEFT JOIN project_environments e ON e.space_id=d.space_id AND e.project_id=d.project_id AND e.id=d.environment
 LEFT JOIN project_variable_sets c ON c.space_id=d.space_id AND c.project_id=d.project_id AND d.environment='set:'||c.id
 WHERE d.space_id=? AND d.id=?`, a.Space, v.ID).Scan(&p.LatestVersion, &p.LatestValue, &p.ProjectName, &p.EnvironmentName)
			if err != nil {
				return err
			}
			if !settingValue(v.Kind, v.Value) || !settingValue(v.Kind, p.LatestValue) {
				continue
			}
			out.Items = append(out.Items, p)
		}
		return nil
	})
	if err != nil {
		return api.SettingPins{}, err
	}
	return out, nil
}

func (s *Service) SettingHistory(ctx context.Context, ref api.SettingRef) (api.SettingHistory, error) {
	var out api.SettingHistory
	err := s.Run(ctx, "projects.setting_history", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.ResolveSetting(ctx, tx, a, ref); err != nil {
			return err
		}
		const query = settingSelect + " AND d.id=?2 ORDER BY v.version DESC"
		rows, err := tx.QueryContext(ctx, query, a.Space, ref.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := readSetting(rows)
			if err != nil {
				return err
			}
			out.Versions = append(out.Versions, v)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		out.Users, err = s.settingUsers(ctx, tx, a, ref.ID)
		return err
	})
	if err != nil {
		return api.SettingHistory{}, err
	}
	return out, nil
}
