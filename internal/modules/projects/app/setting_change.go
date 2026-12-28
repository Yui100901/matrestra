package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/runtimeenv"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

func ordinary(v string, max int) bool {
	return strings.TrimSpace(v) == v && v != "" && utf8.RuneCountInString(v) <= max && sanitize.Redact(v) == v &&
		!strings.Contains(v, "${") && !strings.Contains(v, "{{")
}
func settingValue(kind, value string) bool {
	if !runtimeenv.ValidValue(value) {
		return false
	}
	switch kind {
	case "text":
		return true
	case "number":
		n, err := strconv.ParseFloat(value, 64)
		return err == nil && json.Valid([]byte(value)) && !math.IsNaN(n) && !math.IsInf(n, 0)
	case "boolean":
		return value == "true" || value == "false"
	}
	return false
}

// Named references stay within the same authorization boundary. Store the
// exact source version. Check the complete chain, including older versions
// of the key being edited, to reject logical cycles.
func (s *Service) proposedValue(ctx context.Context, tx *sql.Tx, a access.Subject, c api.SettingChange) (string, error) {
	if c.Source == nil {
		if !settingValue(c.Kind, c.Value) {
			return "", access.ErrInvalid
		}
		return c.Value, nil
	}
	if c.Value != "" {
		return "", access.ErrInvalid
	}
	ref := c.Source
	seen := map[string]bool{}
	var value string
	for ref != nil {
		if len(seen) >= 16 || seen[ref.ID] {
			return "", access.ErrInvalid
		}
		item, err := versionOf(ctx, tx, a.Space, *ref)
		if err != nil {
			return "", err
		}
		if item.SettingScope != c.SettingScope {
			return "", access.ErrDenied
		}
		if item.Name == c.Name || item.Kind != c.Kind {
			return "", access.ErrInvalid
		}
		if len(seen) == 0 {
			var latest int64
			if err := tx.QueryRowContext(ctx, "SELECT version FROM project_settings WHERE space_id=? AND id=? AND active=1", a.Space, item.ID).Scan(&latest); err != nil {
				return "", err
			}
			if item.Version != latest {
				return "", access.ErrConflict
			}
			value = item.Value
		}
		seen[ref.ID] = true
		ref = item.Source
	}
	return value, nil
}

// List only scope names visible to the editor. Local overrides and their
// descendants are excluded. Stop after 100 visible entries, not 100 raw rows.
func (s *Service) inheriting(ctx context.Context, tx *sql.Tx, a access.Subject, c api.SettingChange, out *api.SettingImpact) error {
	if layerKey(c.SettingScope) != "" {
		return nil
	}
	allow, err := s.ScopeFilter(ctx, tx, "projects.settings")
	if errors.Is(err, access.ErrDenied) {
		return nil
	}
	if err != nil {
		return err
	}
	read, err := s.ScopeFilter(ctx, tx, "projects.read")
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT p.id,p.name,coalesce(e.name,''),coalesce(e.id,''),
 EXISTS(SELECT 1 FROM project_settings d WHERE d.active=1 AND d.space_id=p.space_id AND d.project_id=p.id AND d.environment=e.id AND d.name=?2)
 FROM project_workspaces p LEFT JOIN (
  SELECT space_id,project_id,id,name FROM project_environments WHERE space_id=?1
  UNION ALL
  SELECT space_id,project_id,'set:'||id,'变量集合 · '||name FROM project_variable_sets WHERE space_id=?1 AND archived=0
 ) e ON e.space_id=p.space_id AND e.project_id=p.id
 WHERE p.space_id=?1 AND p.retired=0 AND (p.id=?3 OR (?3='' AND NOT EXISTS(
 SELECT 1 FROM project_settings d WHERE d.active=1 AND d.space_id=p.space_id AND d.project_id=p.id AND d.environment='' AND d.name=?2)))
 ORDER BY p.id,e.id`, a.Space, c.Name, c.ProjectID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var previous string
	for rows.Next() {
		var id, project, env, envID string
		var overridden bool
		if err := rows.Scan(&id, &project, &env, &envID, &overridden); err != nil {
			return err
		}
		if !allow(contract.Scope(id)) || !read(contract.Scope(id)) {
			continue
		}
		if previous != id && c.ProjectID == "" {
			out.Inheriting = append(out.Inheriting, project+" · "+id)
		}
		previous = id
		if envID != "" && !overridden {
			out.Inheriting = append(out.Inheriting, project+" / "+env+" · "+strings.TrimPrefix(envID, setPrefix))
		}
		if len(out.Inheriting) > 100 {
			out.Inheriting = out.Inheriting[:100]
			out.More = true
			break
		}
	}
	return rows.Err()
}

type settingPlan struct {
	Change api.SettingChange
	Impact api.SettingImpact
}

func (s *Service) inspectSetting(ctx context.Context, tx *sql.Tx, a access.Subject, c api.SettingChange) (api.SettingImpact, error) {
	return s.inspectVariable(ctx, tx, a, c, false, false)
}

func (s *Service) inspectVariable(ctx context.Context, tx *sql.Tx, a access.Subject, c api.SettingChange, remove, batch bool) (api.SettingImpact, error) {
	out := api.SettingImpact{Version: 1, Users: []api.SettingUse{}, Inheriting: []string{}}
	if (!remove && !runtimeenv.ValidName(c.Name)) || !ordinary(c.Change, 160) {
		return out, access.ErrInvalid
	}
	if err := s.settingScope(ctx, tx, a, c.SettingScope, true); err != nil {
		return out, err
	}
	if c.SetID != "" {
		v, err := lookupSet(ctx, tx, a.Space, c.ProjectID, c.SetID)
		if err != nil {
			return out, err
		}
		out.SetRevision = v.Revision
	}
	current, err := s.effective(ctx, tx, a, c.SettingScope, c.Name)
	if err != nil {
		return out, err
	}
	var base api.SettingRef
	if len(current) > 0 {
		v := current[0]
		base = v.SettingRef
		out.Before = &v
		if v.Kind != c.Kind {
			return out, access.ErrInvalid
		}
		if v.SettingScope == c.SettingScope {
			out.Version = v.Version + 1
			out.Users, err = s.settingUsers(ctx, tx, a, v.ID)
			if err != nil {
				return out, err
			}
		}
	}
	if base != c.Base {
		return out, access.ErrConflict
	}
	if remove {
		if out.Before == nil || out.Before.Name != c.Name || out.Before.SettingScope != c.SettingScope || c.Source != nil || c.Value != "" {
			return out, access.ErrInvalid
		}
		out.Version = 0
		if c.ProjectID != "" {
			var parent api.SettingScope
			if layerKey(c.SettingScope) != "" {
				parent.ProjectID = c.ProjectID
			}
			if err := s.settingScope(ctx, tx, a, parent, false); err == nil {
				next, err := s.effective(ctx, tx, a, parent, c.Name)
				if err != nil {
					return out, err
				}
				if len(next) > 0 {
					out.Fallback = &next[0]
				}
			} else if !errors.Is(err, access.ErrDenied) {
				return out, err
			}
		}
		return out, s.inheriting(ctx, tx, a, c, &out)
	}
	// Disallow a type mismatch anywhere in this inheritance chain, including
	// when adding a parent default after an environment was configured.
	var mismatch bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM project_settings WHERE space_id=?1 AND name=?2 AND kind<>?3
 AND (active=1 OR (project_id=?4 AND environment=?5))
 AND (?4='' OR project_id='' OR project_id=?4 AND (environment='' OR ?5='' OR environment=?5)))`,
		a.Space, c.Name, c.Kind, c.ProjectID, layerKey(c.SettingScope)).Scan(&mismatch)
	if err != nil {
		return out, err
	}
	if mismatch {
		return out, access.ErrConflict
	}
	if out.Version == 1 {
		if !batch {
			if err := checkVariableCount(ctx, tx, a.Space, c.SettingScope, 1); err != nil {
				return out, err
			}
		}
		err = tx.QueryRowContext(ctx, "SELECT version+1 FROM project_settings WHERE space_id=? AND project_id=? AND environment=? AND name=? AND active=0", a.Space, c.ProjectID, layerKey(c.SettingScope), c.Name).Scan(&out.Version)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return out, err
		}
	}
	if out.Version > 256 {
		return out, access.ErrLimit
	}
	out.Value, err = s.proposedValue(ctx, tx, a, c)
	if err != nil {
		return out, err
	}
	if err := s.inheriting(ctx, tx, a, c, &out); err != nil {
		return out, err
	}
	raw, err := json.Marshal(settingPlan{c, out})
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256(raw)
	out.Stamp = hex.EncodeToString(sum[:])
	return out, nil
}

func (s *Service) PreviewSetting(ctx context.Context, c api.SettingChange) (api.SettingImpact, error) {
	var out api.SettingImpact
	err := s.Run(ctx, "projects.setting_preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = s.inspectSetting(ctx, tx, a, c)
		return err
	})
	if err != nil {
		return api.SettingImpact{}, err
	}
	return out, nil
}

func (s *Service) ReviewSetting(ctx context.Context, in api.SettingReview) (api.Ticket, error) {
	return s.Acknowledge(ctx, "projects.setting_publish", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		v, err := s.inspectSetting(ctx, tx, a, in.Change)
		if err != nil {
			return nil, err
		}
		if v.Stamp != in.Stamp {
			return nil, access.ErrConflict
		}
		return settingPlan{in.Change, v}, nil
	})
}

func (s *Service) ApplySetting(ctx context.Context, in api.SettingApply) (api.Setting, error) {
	var out api.Setting
	err := s.Run(ctx, "projects.setting_apply", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		c := in.Change
		v, err := s.inspectSetting(ctx, tx, a, c)
		if err != nil {
			return err
		}
		if err := s.ConsumeImpact(ctx, tx, in.Token, "projects.setting_publish", settingPlan{c, v}); err != nil {
			return err
		}
		if err := advanceSet(ctx, tx, a.Space, c.SettingScope, v.SetRevision); err != nil {
			return err
		}
		return s.storeSetting(ctx, tx, a, c, v, &out)
	})
	if err != nil {
		return api.Setting{}, err
	}
	return out, nil
}

func checkVariableCount(ctx context.Context, tx *sql.Tx, space string, scope api.SettingScope, delta int) error {
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM project_settings WHERE space_id=? AND project_id=? AND environment=? AND active=1", space, scope.ProjectID, layerKey(scope)).Scan(&count); err != nil {
		return err
	}
	if count+delta > 128 {
		return access.ErrLimit
	}
	return nil
}

func (s *Service) storeSetting(ctx context.Context, tx *sql.Tx, a access.Subject, c api.SettingChange, v api.SettingImpact, out *api.Setting) error {
	id := c.Base.ID
	if v.Version == 1 {
		id = rand.Text()
		if _, err := tx.ExecContext(ctx, "INSERT INTO project_settings(space_id,id,project_id,environment,name,kind,version) VALUES(?,?,?,?,?,?,1)", a.Space, id, c.ProjectID, layerKey(c.SettingScope), c.Name, c.Kind); err != nil {
			return err
		}
	} else if v.Before == nil || v.Before.SettingScope != c.SettingScope {
		// Re-creating a removed key appends to its history. Never recycle a pin.
		err := tx.QueryRowContext(ctx, `UPDATE project_settings SET active=1,version=version+1
    WHERE active=0 AND space_id=? AND project_id=? AND environment=? AND name=? AND version=? RETURNING id`,
			a.Space, c.ProjectID, layerKey(c.SettingScope), c.Name, v.Version-1).Scan(&id)
		if err != nil {
			return err
		}
	} else {
		result, err := tx.ExecContext(ctx, "UPDATE project_settings SET version=version+1 WHERE active=1 AND space_id=? AND id=? AND version=?", a.Space, id, c.Base.Version)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return access.ErrConflict
		}
	}
	var source, revision any
	if c.Source != nil {
		source, revision = c.Source.ID, c.Source.Version
	}
	now := s.Bus.Now().UnixMilli()
	if _, err := tx.ExecContext(ctx, `INSERT INTO project_setting_versions(space_id,id,version,value,source_id,source_version,changes,member_id,at)
 VALUES(?,?,?,?,?,?,?,?,?)`, a.Space, id, v.Version, v.Value, source, revision, c.Change, a.Member, now); err != nil {
		return err
	}
	*out = api.Setting{SettingScope: c.SettingScope, SettingRef: api.SettingRef{ID: id, Version: v.Version}, Name: c.Name, Kind: c.Kind, Value: v.Value, Source: c.Source, Change: c.Change, Member: a.Member, At: now}
	return s.Audit(ctx, tx, a, "projects.setting_publish", id+"."+strconv.FormatInt(v.Version, 10))
}
