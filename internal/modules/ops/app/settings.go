package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain/constraints"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

// PolicyCount is independent from installed defaults. Never return the
// stored command lines, root paths or individual servers to module checks.
func (s *Service) PolicyCount(ctx context.Context, tx *sql.Tx, space string) (int, error) {
	var n int
	err := tx.QueryRowContext(ctx, "SELECT count(*) FROM ops_server_policies WHERE space_id=?", space).Scan(&n)
	return n, err
}

func (s *Service) loadPolicy(ctx context.Context, tx *sql.Tx, space, id string) (api.OpsServerPolicy, error) {
	var raw []byte
	var revision int64
	err := tx.QueryRowContext(ctx, "SELECT revision,policy FROM ops_server_policies WHERE space_id=? AND node_id=?", space, id).Scan(&revision, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return api.OpsServerPolicy{NodeID: id, Lifecycle: s.Lifecycle, Disabled: []string{}, Commands: []api.OpsCommandRule{}}, nil
	}
	var p api.OpsServerPolicy
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal(raw, &p); err != nil {
		return p, err
	}
	if p.NodeID != id || p.Revision != revision || revision <= 0 {
		return p, access.ErrConflict
	}
	return p, nil
}

// ArchiveRoot is for host adapters only. Resolve the same live SSH target,
// permissions and deployment protection as a normal file-write operation.
func (s *Service) ArchiveRoot(ctx context.Context, tx *sql.Tx, a access.Subject, nodeID string) (string, int64, error) {
	if !domain.ID.MatchString(nodeID) || s.Bus.Require(ctx, tx, "ops") != nil || s.Protect == nil || s.Freeze == nil {
		return "", 0, access.ErrDenied
	}
	for _, point := range []string{"nodes.read", "ops.read", "ops.file_write"} {
		if s.Background(ctx, tx, a, point, scope(nodeID)) != nil {
			return "", 0, access.ErrDenied
		}
	}
	t, err := s.Freeze(ctx, tx, a, nodeID)
	if err != nil || t.Binding.NodeID != nodeID || t.Binding.Trusted.Fingerprint == "" || s.Protect(ctx, tx, t, "write") != nil {
		return "", 0, access.ErrDenied
	}
	p, err := s.loadPolicy(ctx, tx, a.Space, nodeID)
	if err != nil {
		return "", 0, access.ErrDenied
	}
	root := p.Root
	if root == "" {
		root = s.BaseRoot
	}
	if !constraints.ValidRoot(root) {
		return "", 0, access.ErrDenied
	}
	return root, p.Revision, nil
}

func (s *Service) hasLifecycle(ctx context.Context, tx *sql.Tx, a access.Subject, allow access.Filter) (bool, error) {
	rows, err := tx.QueryContext(ctx, "SELECT node_id FROM ops_server_policies WHERE space_id=? AND json_extract(CAST(policy AS TEXT),'$.lifecycle')=1", a.Space)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return false, err
		}
		if allow(scope(id)) {
			return true, nil
		}
	}
	return false, rows.Err()
}

func (s *Service) policyVersion(p api.OpsServerPolicy) string {
	if p.Revision == 0 {
		return s.ConfigVersion
	}
	return fmt.Sprintf("%s:%d", s.ConfigVersion, p.Revision)
}

// Operators see only approved command and preset identifiers. Executables,
// arguments and inherited root paths are restricted to policy administrators.
func (s *Service) catalogFor(p api.OpsServerPolicy) []api.OpsCommand {
	catalog := []api.OpsCommand{}
	for _, id := range s.Commands {
		if slices.Contains(p.Disabled, id) {
			continue
		}
		item, _, ok := command(s.Catalog, id, "")
		if !ok {
			item = api.OpsCommand{ID: id, TimeoutSeconds: 8, Presets: []api.OpsCommandPreset{}}
		}
		catalog = append(catalog, item)
	}
	for _, rule := range p.Commands {
		// An environment entry added after this policy was saved must never
		// change what an existing online command means or make it read-only.
		if slices.Contains(s.Commands, rule.ID) {
			catalog = slices.DeleteFunc(catalog, func(v api.OpsCommand) bool { return v.ID == rule.ID })
			continue
		}
		item := api.OpsCommand{ID: rule.ID, Description: rule.Description, TimeoutSeconds: rule.TimeoutSeconds, Presets: []api.OpsCommandPreset{}}
		for _, v := range rule.Presets {
			item.Presets = append(item.Presets, api.OpsCommandPreset{ID: v.ID, Label: v.Label})
		}
		catalog = append(catalog, item)
	}
	return catalog
}

// InvocationPolicy contains only the selected override. Freeze and all later
// guard checks reconstruct it from the current policy in the same transaction.
type InvocationPolicy struct {
	Revision  int64
	Root      string
	Lifecycle bool
	Args      []string
	Timeout   int
}

func (s *Service) pinPolicy(f *snapshot, p api.OpsServerPolicy) error {
	d := f.Change.Definition
	v := InvocationPolicy{Revision: p.Revision, Root: p.Root, Lifecycle: p.Lifecycle}
	switch d.Kind {
	case "command":
		if _, _, ok := command(s.catalogFor(p), d.Command, d.Preset); !ok {
			return access.ErrInvalid
		}
		for _, cmd := range p.Commands {
			if cmd.ID != d.Command {
				continue
			}
			v.Args, v.Timeout = cmd.Args, cmd.TimeoutSeconds
			for _, preset := range cmd.Presets {
				if preset.ID == d.Preset {
					v.Args = slices.Concat(cmd.Args, preset.Args)
				}
			}
			// One batch must have one meaning even if different administrators
			// reused the same ID on different hosts.
			for _, other := range f.Policies {
				if !slices.Equal(v.Args, other.Args) {
					return access.ErrConflict
				}
			}
		}
	case "restart", "offline":
		if !v.Lifecycle {
			return access.ErrInvalid
		}
	}
	if p.Revision > 0 {
		if f.Policies == nil {
			f.Policies = map[string]InvocationPolicy{}
		}
		f.Policies[p.NodeID] = v
	}
	return nil
}

func validText(v string) bool {
	return strings.TrimSpace(v) != "" && len(v) <= 256 && strings.IndexFunc(v, unicode.IsControl) < 0 && sanitize.Redact(v) == v
}
func validArgs(v []string) bool {
	return constraints.ValidArgs(v) && v[0] != "/" && sanitize.Redact(strings.Join(v, " ")) == strings.Join(v, " ")
}
func (s *Service) validPolicy(p api.OpsServerPolicy) bool {
	if p.Revision < 0 || p.Root != "" && !constraints.ValidRoot(p.Root) || len(p.Commands) > 64 || p.Commands == nil || p.Disabled == nil {
		return false
	}
	seen := map[string]bool{}
	for _, id := range p.Disabled {
		if !slices.Contains(s.Commands, id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	for _, cmd := range p.Commands {
		if !domain.ID.MatchString(cmd.ID) || seen[cmd.ID] || slices.Contains(s.Commands, cmd.ID) || !validText(cmd.Description) || !validArgs(cmd.Args) || cmd.TimeoutSeconds < 1 || cmd.TimeoutSeconds > 8 || len(cmd.Presets) > 32 || cmd.Presets == nil {
			return false
		}
		seen[cmd.ID] = true
		presets := map[string]bool{}
		for _, v := range cmd.Presets {
			if !domain.ID.MatchString(v.ID) || presets[v.ID] || !validText(v.Label) || len(v.Args) == 0 || !validArgs(slices.Concat(cmd.Args, v.Args)) {
				return false
			}
			presets[v.ID] = true
		}
	}
	return true
}

func (s *Service) settings(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (api.OpsSettings, error) {
	var out api.OpsSettings
	if !domain.ID.MatchString(id) {
		return out, access.ErrInvalid
	}
	if err := s.Bus.Require(ctx, tx, "ops"); err != nil {
		return out, err
	}
	for _, point := range []string{"nodes.read", "ops.read", "ops.configure"} {
		if err := s.Background(ctx, tx, a, point, scope(id)); err != nil {
			return out, err
		}
	}
	node, err := s.Resolve(ctx, tx, a.Space, id)
	if err != nil || node.ID != id || node.Retired || node.Kind != "server" {
		return out, access.ErrDenied
	}
	p, err := s.loadPolicy(ctx, tx, a.Space, id)
	if err != nil {
		return out, err
	}
	return api.OpsSettings{Name: node.Name, Policy: p, Base: s.catalogFor(api.OpsServerPolicy{}), BaseRoot: s.BaseRoot, BaseLifecycle: s.Lifecycle}, nil
}

func (s *Service) Settings(ctx context.Context, in api.NodeRef) (api.OpsSettings, error) {
	var out api.OpsSettings
	err := s.LocalRead(ctx, "ops.settings_read", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = s.settings(ctx, tx, a, in.ID)
		return err
	})
	return out, err
}

type policyImpact struct {
	Before api.OpsSettings
	After  api.OpsServerPolicy
	Config string
}

func (s *Service) policyImpact(ctx context.Context, tx *sql.Tx, a access.Subject, p api.OpsServerPolicy) (policyImpact, error) {
	current, err := s.settings(ctx, tx, a, p.NodeID)
	if err != nil {
		return policyImpact{}, err
	}
	if current.Policy.Revision != p.Revision {
		return policyImpact{}, access.ErrConflict
	}
	if !s.validPolicy(p) {
		return policyImpact{}, access.ErrInvalid
	}
	return policyImpact{Before: current, After: p, Config: s.ConfigVersion}, nil
}
func (s *Service) SettingsReview(ctx context.Context, p api.OpsServerPolicy) (api.Ticket, error) {
	return s.Acknowledge(ctx, "ops.settings", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.policyImpact(ctx, tx, a, p)
	})
}
func (s *Service) SettingsApply(ctx context.Context, in api.OpsSettingsApply) (api.OpsSettings, error) {
	var out api.OpsSettings
	err := s.Run(ctx, "ops.settings", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		p := in.Policy
		impact, err := s.policyImpact(ctx, tx, a, p)
		if err != nil {
			return err
		}
		if err := s.ConsumeImpact(ctx, tx, in.Token, "ops.settings", impact); err != nil {
			return err
		}
		p.Revision++
		raw, err := json.Marshal(p)
		if err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO ops_server_policies(space_id,node_id,revision,policy) VALUES(?,?,?,?)
 ON CONFLICT(space_id,node_id) DO UPDATE SET revision=excluded.revision,policy=excluded.policy
 WHERE ops_server_policies.revision=?`, a.Space, p.NodeID, p.Revision, raw, in.Policy.Revision)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil {
			return err
		} else if n != 1 {
			return access.ErrConflict
		}
		if err := s.Audit(ctx, tx, a, "ops.settings", p.NodeID); err != nil {
			return err
		}
		out = impact.Before
		out.Policy = p
		return nil
	})
	return out, err
}
