package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// The library is separate from engine_graphs. It has no runnable or
// publishable identity. Read access follows the source graph even when its
// draft has advanced; neither a project grant alone nor an old link suffices.
func (s *Service) presetProject(ctx context.Context, tx *sql.Tx, a access.Subject, id string, manage bool) error {
	if !runKey.MatchString(id) {
		return access.ErrInvalid
	}
	if s.CheckProject == nil {
		return access.ErrDenied
	}
	if manage {
		if err := s.Check(ctx, tx, "engine.create"); err != nil {
			return err
		}
	}
	return s.CheckProject(ctx, tx, a, id, manage)
}

func (s *Service) FlowPresets(ctx context.Context, in api.ProjectRef) ([]api.FlowPresetInfo, error) {
	items := []api.FlowPresetInfo{}
	err := s.LocalRead(ctx, "engine.presets.list", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.presetProject(ctx, tx, a, in.ID, false); err != nil {
			return err
		}
		allow, err := s.ScopeFilter(ctx, tx, "engine.read")
		if err != nil {
			return err
		}
		manage := s.presetProject(ctx, tx, a, in.ID, true) == nil
		rows, err := tx.QueryContext(ctx, `SELECT p.id,p.revision,p.name,p.description,p.source_id,p.entries,p.dependencies
 FROM engine_presets p JOIN engine_graphs g ON p.space_id=g.space_id AND p.source_id=g.id AND p.project_id=g.project_id
 WHERE p.space_id=? AND p.project_id=? ORDER BY p.name,p.id`, a.Space, in.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p api.FlowPresetInfo
			p.ProjectID = in.ID
			if err := rows.Scan(&p.ID, &p.Revision, &p.Name, &p.Description, &p.SourceID, &p.Entries, &p.Dependencies); err != nil {
				return err
			}
			scope := contract.Scope(p.SourceID)
			if !allow(scope) {
				continue
			}
			p.Writable = manage && s.Demand(ctx, tx, "engine.edit", scope) == nil
			if s.Demand(ctx, tx, "engine.rules", scope) != nil {
				p.Dependencies = 0
			}
			items = append(items, p)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return items, nil
}

func (s *Service) readPreset(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.FlowPresetRef, write bool) (api.FlowPreset, error) {
	var p api.FlowPreset
	if ref.Revision < 1 || !runKey.MatchString(ref.ID) {
		return p, access.ErrInvalid
	}
	if err := s.presetProject(ctx, tx, a, ref.ProjectID, write); err != nil {
		return p, err
	}
	p.FlowPresetRef = ref
	var raw, rules []byte
	err := tx.QueryRowContext(ctx, `SELECT p.name,p.description,p.source_id,p.revision,p.entries,p.dependencies,p.draft,p.rules
 FROM engine_presets p JOIN engine_graphs g ON p.space_id=g.space_id AND p.source_id=g.id AND p.project_id=g.project_id
 WHERE p.space_id=? AND p.project_id=? AND p.id=?`, a.Space, ref.ProjectID, ref.ID).
		Scan(&p.Name, &p.Description, &p.SourceID, &p.Revision, &p.Entries, &p.Dependencies, &raw, &rules)
	if err != nil {
		return api.FlowPreset{}, checked(err)
	}
	scope := contract.Scope(p.SourceID)
	if err := s.Demand(ctx, tx, "engine.read", scope); err != nil {
		return api.FlowPreset{}, err
	}
	p.Writable = s.Demand(ctx, tx, "engine.edit", scope) == nil && (write || s.presetProject(ctx, tx, a, ref.ProjectID, true) == nil)
	if write && !p.Writable {
		return api.FlowPreset{}, access.ErrDenied
	}
	if p.Revision != ref.Revision {
		return api.FlowPreset{}, access.ErrConflict
	}
	if json.Unmarshal(raw, &p.Draft) != nil || json.Unmarshal(rules, &p.Rules) != nil {
		return api.FlowPreset{}, access.ErrConflict
	}
	return p, nil
}

func (s *Service) FlowPreset(ctx context.Context, in api.FlowPresetRef) (api.FlowPreset, error) {
	var p api.FlowPreset
	err := s.LocalRead(ctx, "engine.presets.detail", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		p, err = s.readPreset(ctx, tx, a, in, false)
		if err != nil {
			return err
		}
		p.Rules = s.visiblePresetRules(ctx, tx, p)
		p.Dependencies = len(p.Rules)
		return nil
	})
	if err != nil {
		return api.FlowPreset{}, err
	}
	return p, nil
}

func (s *Service) copyPreset(ctx context.Context, tx *sql.Tx, a access.Subject, v api.SaveFlowPreset, p *api.FlowPreset) error {
	q := *v.Source
	if q.Preset || q.ProjectID != p.ProjectID || q.Revision < 1 || len(v.Entries) < 1 || len(v.Entries) > 256 || len(v.Rules) > 32 || !runKey.MatchString(q.ID) {
		return access.ErrInvalid
	}
	if err := s.Demand(ctx, tx, "engine.edit", contract.Scope(q.ID)); err != nil {
		return err
	}
	d, err := s.previewBase(ctx, tx, a, q.ID, q.Revision)
	if err != nil {
		return err
	}
	if err = tx.QueryRowContext(ctx, "SELECT project_id FROM engine_graphs WHERE space_id=? AND id=?", a.Space, q.ID).Scan(&d.ProjectID); err != nil {
		return checked(err)
	}
	if d.ProjectID != p.ProjectID {
		return access.ErrDenied
	}
	if d.Latest != q.Latest {
		return access.ErrConflict
	}
	fragment, ok := selectTemplateEntries(d.Draft, v.Entries)
	if !ok || !safeDraft(fragment) {
		return access.ErrInvalid
	}
	registry, err := s.current(ctx, tx)
	if err != nil {
		return err
	}
	plan, issues := registry.Compile(fragment)
	if len(issues) > 0 {
		return access.ErrInvalid
	}
	for i, n := range fragment.Nodes {
		// Sealed personal resources and fixed variable or credential
		// references are not project template material.
		if len(n.Environment) > 0 || len(n.BuildArgs) > 0 {
			return access.ErrInvalid
		}
		for _, port := range slices.Concat(n.Parameters, n.Outputs) {
			if port.Kind == "credential" || port.Setting != nil {
				return access.ErrInvalid
			}
		}
		for _, step := range plan.Steps {
			if step.Type != n.Type || step.Version != n.Version {
				continue
			}
			for _, in := range n.Inputs {
				if slices.ContainsFunc(step.Inputs, func(port api.GraphPort) bool { return port.Name == in.Name && port.Kind == "credential" }) {
					return access.ErrInvalid
				}
			}
		}
		fragment.Nodes[i].Sources = []string{}
	}
	p.Draft = fragment
	p.Entries = len(v.Entries)
	p.SourceID = q.ID
	p.Rules, err = s.copyPresetRules(ctx, tx, a, v, d)
	p.Dependencies = len(p.Rules)
	return err
}

func (s *Service) SaveFlowPreset(ctx context.Context, v api.SaveFlowPreset) (api.FlowPresetInfo, error) {
	var p api.FlowPreset
	err := s.Run(ctx, "engine.presets.save", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if !domain.Text(v.Name, 100) || strings.TrimSpace(v.Name) == "" || !domain.Text(v.Description, 400) {
			return access.ErrInvalid
		}
		var err error
		if v.ID == "" {
			if v.Revision != 0 || v.Source == nil {
				return access.ErrInvalid
			}
			if err = s.presetProject(ctx, tx, a, v.ProjectID, true); err != nil {
				return err
			}
			p.ProjectID = v.ProjectID
			p.ID, err = access.CreationID(a, "engine.presets", v.RequestID)
			if err != nil {
				return err
			}
			p.Writable = true
		} else {
			if v.RequestID != "" {
				return access.ErrInvalid
			}
			p, err = s.readPreset(ctx, tx, a, v.FlowPresetRef, true)
			if err != nil {
				return err
			}
		}
		if v.Source != nil {
			if err = s.copyPreset(ctx, tx, a, v, &p); err != nil {
				return err
			}
		} else if len(v.Entries) > 0 || len(v.Rules) > 0 {
			return access.ErrInvalid
		}
		p.Name, p.Description = strings.TrimSpace(v.Name), strings.TrimSpace(v.Description)
		p.Revision++
		draft, err := json.Marshal(p.Draft)
		if err != nil || len(draft) > 512*1024 {
			return access.ErrInvalid
		}
		rules, err := json.Marshal(p.Rules)
		if err != nil || len(rules) > 128*1024 {
			return access.ErrInvalid
		}
		var result sql.Result
		if v.ID == "" {
			result, err = tx.ExecContext(ctx, `INSERT INTO engine_presets(space_id,project_id,id,source_id,revision,name,description,entries,dependencies,draft,rules)
 VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, a.Space, p.ProjectID, p.ID, p.SourceID, p.Revision, p.Name, p.Description, p.Entries, p.Dependencies, draft, rules)
		} else {
			result, err = tx.ExecContext(ctx, `UPDATE OR IGNORE engine_presets SET source_id=?,revision=?,name=?,description=?,entries=?,dependencies=?,draft=?,rules=?
 WHERE space_id=? AND project_id=? AND id=? AND revision=?`, p.SourceID, p.Revision, p.Name, p.Description, p.Entries, p.Dependencies, draft, rules, a.Space, p.ProjectID, p.ID, v.Revision)
		}
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return access.ErrConflict
		}
		return s.Audit(ctx, tx, a, "engine.presets.save", p.ID)
	})
	if err != nil {
		return api.FlowPresetInfo{}, err
	}
	return p.FlowPresetInfo, nil
}

func (s *Service) RemoveFlowPreset(ctx context.Context, v api.FlowPresetRef) (api.FlowPresetRef, error) {
	err := s.Run(ctx, "engine.presets.remove", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.readPreset(ctx, tx, a, v, true); err != nil {
			return err
		}
		r, err := tx.ExecContext(ctx, "DELETE FROM engine_presets WHERE space_id=? AND project_id=? AND id=? AND revision=?", a.Space, v.ProjectID, v.ID, v.Revision)
		if err != nil {
			return err
		}
		if n, err := r.RowsAffected(); err != nil || n != 1 {
			return access.ErrConflict
		}
		return s.Audit(ctx, tx, a, "engine.presets.remove", v.ID)
	})
	if err != nil {
		return api.FlowPresetRef{}, err
	}
	return v, nil
}
