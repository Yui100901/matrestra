package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// Resolve only the requested entry at runtime. A draft author and publisher
// must be allowed to read every reference. Never cache across transactions.
func (s *Service) settings(ctx context.Context, tx *sql.Tx, a access.Subject, d api.GraphDraft, entry string) (map[api.SettingRef]string, error) {
	seen := map[api.SettingRef]api.Setting{}
	values := map[api.SettingRef]string{}
	count := 0
	for _, node := range d.Nodes {
		if entry != "" && entry != node.ID {
			continue
		}
		for _, p := range node.Outputs {
			if p.Setting != nil {
				return nil, access.ErrInvalid
			}
		}
		for _, p := range node.Parameters {
			if p.Setting == nil {
				continue
			}
			count++
			if count > 64 || node.Type != "engine.start" || !domain.ValidSetting(p) {
				return nil, access.ErrInvalid
			}
			if s.ResolveSetting == nil {
				return nil, access.ErrDenied
			}
			ref := *p.Setting
			v, ok := seen[ref]
			if !ok {
				var err error
				v, err = s.ResolveSetting(ctx, tx, a, ref)
				if err != nil {
					return nil, err
				}
				seen[ref] = v
			}
			if v.SettingRef != ref || v.Kind != p.Kind || !domain.ValidValue(p, v.Value) {
				return nil, access.ErrInvalid
			}
			values[ref] = v.Value
		}
	}
	return values, nil
}

func (s *Service) entryValues(ctx context.Context, tx *sql.Tx, a access.Subject, plan api.GraphPlan, entry, source string, input []api.GraphValue) ([]api.GraphValue, error) {
	fixed, err := s.settings(ctx, tx, a, plan.Draft, entry)
	if err != nil {
		return nil, err
	}
	result, err := domain.BoundEntry(plan, entry, source, input, fixed)
	if err != nil {
		return nil, access.ErrInvalid
	}
	return result, nil
}

func indexSettings(ctx context.Context, tx *sql.Tx, space, id string, version int64, d api.GraphDraft) error {
	for _, n := range d.Nodes {
		for _, arg := range n.BuildArgs {
			if _, err := tx.ExecContext(ctx, "INSERT INTO engine_setting_uses(space_id,graph_id,version,entry,parameter,setting_id,setting_version) VALUES(?,?,?,?,?,?,?)", space, id, version, n.ID, arg.Name, arg.Setting.ID, arg.Setting.Version); err != nil {
				return err
			}
		}
		for _, p := range n.Parameters {
			if p.Setting == nil {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO engine_setting_uses(space_id,graph_id,version,entry,parameter,setting_id,setting_version)
 VALUES(?,?,?,?,?,?,?)`, space, id, version, n.ID, p.Name, p.Setting.ID, p.Setting.Version); err != nil {
				return err
			}
		}
	}
	return nil
}

// SettingUsers reports active publications. The host only installs this
// provider on assemblies with both projects and the graph engine.
func (s *Service) SettingUsers(ctx context.Context, tx *sql.Tx, a access.Subject, id string) ([]api.SettingUse, error) {
	if err := s.Bus.Require(ctx, tx, "engine"); err != nil {
		if errors.Is(err, work.ErrUnavailable) || errors.Is(err, access.ErrDenied) {
			return nil, nil
		}
		return nil, err
	}
	allow, err := s.ScopeFilter(ctx, tx, "engine.read")
	if errors.Is(err, access.ErrDenied) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT u.graph_id,v.name,u.version,u.entry,u.parameter,u.setting_version
 FROM engine_setting_uses u JOIN engine_graphs g ON g.space_id=u.space_id AND g.id=u.graph_id AND g.latest=u.version
 JOIN engine_versions v ON v.space_id=u.space_id AND v.graph_id=u.graph_id AND v.version=u.version
 WHERE u.space_id=? AND u.setting_id=? ORDER BY u.graph_id,u.entry,u.parameter`, a.Space, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.SettingUse
	for rows.Next() {
		v := api.SettingUse{Kind: "graph"}
		var entry, param string
		if err := rows.Scan(&v.ID, &v.Name, &v.Version, &entry, &param, &v.Pinned); err != nil {
			return nil, err
		}
		if allow(contract.Scope(v.ID)) {
			v.Name += " / " + entry + "." + param
			out = append(out, v)
		}
	}
	return out, rows.Err()
}
