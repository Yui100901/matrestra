package app

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

// Hooks() withholds the credential field from non-managers. Use the same
// project and trigger checks here. Never project event deliveries or owners.
func (s *Service) credentialHooks(ctx context.Context, tx *sql.Tx, a access.Subject, v api.Credential, out *api.VaultUsage) error {
	out.Sources = append(out.Sources, "hooks")
	rows, err := tx.QueryContext(ctx, `SELECT project_id,id,snapshot FROM delivery_hooks WHERE space_id=? AND method='hook'
        AND json_extract(CAST(snapshot AS TEXT),'$.Config.credentialId')=? ORDER BY project_id,alias`, a.Space, v.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var project, id string
		var raw []byte
		if err = rows.Scan(&project, &id, &raw); err != nil {
			return err
		}
		p, e := s.authorize(ctx, tx, a, project, "delivery.trigger")
		if e != nil || p.ID != project {
			continue
		}
		var h hook
		if err = json.Unmarshal(raw, &h); err != nil {
			return err
		}
		c := h.Config
		if h.Sources.Actor.Space != a.Space || h.Sources.Set.ProjectID != project || c.ID != id || c.ProjectID != project || c.Method != "hook" || c.CredentialID != v.ID {
			continue
		}
		state := "disabled"
		if c.Enabled {
			state = "enabled"
			set, _, e := sources(ctx, tx, a.Space, project)
			if e != nil {
				return e
			}
			if set.Revision != h.Sources.Set.Revision {
				state = "stale"
			}
		}
		loc := api.VaultLocation{Kind: "hook", ID: project, Revision: c.Revision, Alias: c.Alias}
		out.Current = append(out.Current, api.VaultConsumer{VaultLocation: loc, Name: sanitize.Redact(p.Name), Version: c.Version, State: state})
	}
	return rows.Err()
}

// Only project current configuration after visibility has been established
// for every referenced machine. This is a local read, including for old
// credential versions. It cannot open an SSH or database connection.
func (s *Service) credentialMachine(ctx context.Context, tx *sql.Tx, a access.Subject, project string, m api.ProjectUse, b api.SSHBinding) bool {
	if s.Use == nil || m.ProjectID != project || m.Target == "" || m.Target != b.NodeID || s.Use(ctx, tx, a, m) != nil {
		return false
	}
	scope := nodes.Scope(api.Node{ID: m.Target, Kind: "server"})
	for _, point := range []string{"nodes.read", "ssh.read"} {
		if s.Background(ctx, tx, a, point, scope) != nil {
			return false
		}
	}
	return true
}

func (s *Service) credentialProtection(ctx context.Context, tx *sql.Tx, a access.Subject, v api.Credential, out *api.VaultUsage) error {
	out.Sources = append(out.Sources, "protection")
	rows, err := tx.QueryContext(ctx, `SELECT project_id,service,revision FROM delivery_protection WHERE space_id=?
        AND instr(CAST(snapshot AS TEXT),?)>0 ORDER BY project_id,service`, a.Space, v.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		k := protectionScope{Space: a.Space}
		var rev int64
		if err = rows.Scan(&k.Project, &k.Service, &rev); err != nil {
			return err
		}
		p, e := s.authorize(ctx, tx, a, k.Project, protect)
		if e != nil || p.ID != k.Project {
			continue
		}
		current, e := k.version(ctx, tx)
		if e != nil {
			continue
		}
		policy, _, stale, e := k.policy(ctx, tx)
		c, grants := policy.Config, policy.Access
		if e != nil || c.Revision != rev || !s.credentialMachine(ctx, tx, a, k.Project, c.Source.Machine, grants.Source.Binding) ||
			!s.credentialMachine(ctx, tx, a, k.Project, c.Storage, grants.Storage.Binding) ||
			c.Verify != nil && !s.credentialMachine(ctx, tx, a, k.Project, c.Verify.Machine, grants.Verify.Binding) {
			continue
		}
		state := "configured"
		if stale || current != grants.ServiceRevision {
			state = "stale"
		}
		add := func(kind, id string, version int64) {
			if id != v.ID || version < 1 {
				return
			}
			loc := api.VaultLocation{Kind: kind, ID: k.Project, Revision: rev, Alias: k.Service}
			out.Current = append(out.Current, api.VaultConsumer{VaultLocation: loc, Name: sanitize.Redact(p.Name), Version: version, State: state})
		}
		if v.Purpose == "delivery" {
			add("backup_database", c.Source.CredentialID, c.Source.Version)
			if c.Verify != nil {
				add("verify_database", c.Verify.CredentialID, c.Verify.Version)
			}
		} else {
			add("backup_source", grants.Source.Binding.CredentialID, grants.Source.Binding.Version)
			add("backup_storage", grants.Storage.Binding.CredentialID, grants.Storage.Binding.Version)
			if c.Verify != nil {
				add("backup_verify", grants.Verify.Binding.CredentialID, grants.Verify.Binding.Version)
			}
		}
	}
	return rows.Err()
}

// Treat the stored profile or target as evidence only of its own frozen
// SSH binding. Never infer a match from a host's present-day credential.
func (s *Service) credentialMachines(ctx context.Context, tx *sql.Tx, a access.Subject, v api.Credential, out *api.VaultUsage) error {
	out.Sources = append(out.Sources, "machines")
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT 'target',project_id,id FROM delivery_targets
        WHERE space_id=? AND json_extract(CAST(snapshot AS TEXT),'$.Binding.credentialId')=?
        UNION ALL SELECT DISTINCT 'profile',project_id,id FROM delivery_profiles
        WHERE space_id=? AND json_extract(CAST(snapshot AS TEXT),'$.Binding.credentialId')=?
        ORDER BY 2,1,3`, a.Space, v.ID, a.Space, v.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, project, id string
		if err = rows.Scan(&kind, &project, &id); err != nil {
			return err
		}
		scope := projects.Scope(project)
		point := "delivery.artifacts"
		if kind == "profile" {
			if s.Demand(ctx, tx, "delivery.configure", scope) != nil && s.Demand(ctx, tx, "delivery.build", scope) != nil {
				continue
			}
			point = ""
		}
		p, e := s.authorize(ctx, tx, a, project, point)
		if e != nil || p.ID != project {
			continue
		}
		var b api.SSHBinding
		var m api.ProjectUse
		var name string
		loc := api.VaultLocation{Kind: kind, ID: project}
		if kind == "target" {
			d, e := loadDestination(ctx, tx, a.Space, id)
			if e != nil || d.Target.ProjectID != project || d.Target.Remove {
				continue
			}
			b, m, name = d.Binding, d.Target.Machine, d.Target.Name
			loc.Revision, loc.Alias = d.Target.Revision, d.Target.Service
		} else {
			f, e := currentProfile(ctx, tx, a.Space, id)
			if e != nil || f.Definition.ProjectID != project {
				continue
			}
			b, m, name = f.Binding, f.Definition.Machine, f.Definition.Name
			loc.Revision = f.Definition.Revision
		}
		if b.CredentialID != v.ID || b.Version < 1 || !s.credentialMachine(ctx, tx, a, project, m, b) {
			continue
		}
		out.Current = append(out.Current, api.VaultConsumer{VaultLocation: loc, RecordID: id, Name: sanitize.Redact(p.Name) + " · " + sanitize.Redact(name), Version: b.Version, State: "frozen"})
	}
	return rows.Err()
}
