package app

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/hostpolicy"
)

// The installation can supply read-only defaults. Never mutate that map
// or cache console grants outside the transaction that authorized them.
func (s *Service) registry(ctx context.Context, tx *sql.Tx, space, project string) (gitstore.Registry, error) {
	return s.gitOrigins(ctx, tx, space, project, false)
}

func (s *Service) gitOrigins(ctx context.Context, tx *sql.Tx, space, project string, countAll bool) (gitstore.Registry, error) {
	out := gitstore.Registry{}
	for key := range s.Origins {
		if o, ok := s.Origins.Lookup(space, key); ok && (countAll || o.ProjectID == "" || o.ProjectID == project) {
			out[key] = o
		}
	}
	policy, err := s.gitPolicy(ctx, tx, space)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT name,url,repository,username,repo_id,project_id,algorithm,fingerprint,address FROM delivery_origins
 WHERE space_id=? AND enabled=1 AND (? OR project_id='' OR project_id=?)`, space, countAll, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		o := gitstore.Origin{Space: space}
		if err = rows.Scan(&name, &o.URL, &o.Repository, &o.Username, &o.ID, &o.ProjectID, &o.Algorithm, &o.Fingerprint, &o.Address); err != nil {
			return nil, err
		}
		if o.Fingerprint != "" {
			o.Transport = s.GitSSH
			o.Policy = policy
		}
		if _, reserved := s.Origins.Lookup(space, name); !reserved {
			out[name] = o
		}
	}
	return out, rows.Err()
}

func (s *Service) installedRoles() []hostpolicy.Role {
	roles := make([]hostpolicy.Role, 0, len(s.Hosts)+len(s.Builders))
	for _, b := range s.Builders {
		roles = append(roles, hostpolicy.Role{Host: hostpolicy.Host{Space: b.Space, Fingerprint: b.Fingerprint, User: b.User}, Build: true})
	}
	for _, h := range s.Hosts {
		roles = append(roles, hostpolicy.Role{Host: hostpolicy.Host(h)})
	}
	return roles
}

// SettingsCounts is used by the already authorized module diagnostic view,
// including when delivery is disabled. Do not preview or probe any host.
func (s *Service) SettingsCounts(ctx context.Context, tx *sql.Tx, space string) (git, build, deploy int, err error) {
	registry, err := s.gitOrigins(ctx, tx, space, "", true)
	if err != nil {
		return 0, 0, 0, err
	}
	roles, err := hostpolicy.List(ctx, tx, space)
	if err != nil {
		return 0, 0, 0, err
	}
	for _, r := range append(roles, s.installedRoles()...) {
		if r.Space == space {
			if r.Build {
				build++
			}
			if r.Stage != "" {
				deploy++
			}
		}
	}
	return len(registry), build, deploy, nil
}

func (s *Service) settings(ctx context.Context, tx *sql.Tx, a access.Subject, project string) (api.DeliverySettings, error) {
	space := a.Space
	out := api.DeliverySettings{Sources: []api.DeliverySource{}, Hosts: []api.DeliveryHost{}}
	if err := s.Bus.Require(ctx, tx, "delivery"); err != nil {
		return out, access.ErrDenied
	}
	if err := s.Check(ctx, tx, "platform.modules"); err != nil {
		if errors.Is(err, access.ErrDenied) {
			return out, nil
		}
		return out, err
	}
	if project != "" {
		if _, err := s.authorize(ctx, tx, a, project, "delivery.sources"); err != nil {
			return out, err
		}
	}
	out.CanManage = true
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE((SELECT revision FROM delivery_settings WHERE space_id=?),0)", space).Scan(&out.Revision); err != nil {
		return out, err
	}
	registry, err := s.registry(ctx, tx, space, project)
	if err != nil {
		return out, err
	}
	for _, opt := range registry.Options(space) {
		o := registry[opt.Name]
		v := api.DeliverySource{Name: opt.Name, Repository: o.Repository, ProjectID: o.ProjectID, Algorithm: o.Algorithm, Fingerprint: o.Fingerprint, Address: o.Address}
		if _, env := s.Origins.Lookup(space, opt.Name); !env {
			v.URL, v.Username, v.ID, v.Managed = o.URL, o.Username, o.ID, true
		}
		out.Sources = append(out.Sources, v)
	}
	roles, err := hostpolicy.List(ctx, tx, space)
	if err != nil {
		return out, err
	}
	for _, r := range append(roles, s.installedRoles()...) {
		if r.Space != space {
			continue
		}
		v := api.DeliveryHost{NodeID: r.NodeID, Build: r.Build, Deploy: r.Stage != "", Stage: r.Stage, Managed: r.NodeID != ""}
		if v.Managed {
			v.Fingerprint, v.User, v.Root, v.Probe = r.Fingerprint, r.User, r.Root, r.Probe
		}
		out.Hosts = append(out.Hosts, v)
	}
	return out, nil
}

func (s *Service) Settings(ctx context.Context, in api.DeliverySettingsQuery) (api.DeliverySettings, error) {
	var out api.DeliverySettings
	err := s.Run(ctx, "delivery.settings", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = s.settings(ctx, tx, a, in.ProjectID)
		return err
	})
	return out, err
}

var gitLogin = regexp.MustCompile(`^[A-Za-z0-9_.@+-]{1,128}$`)
var tokenPrefix = regexp.MustCompile(`(?i)^(gh[pousr]_|github_pat_|glpat-|gitea_|bearer |[0-9a-f]{40,}$)`)

// HTTPS sources accept only clean clone URLs. In particular,
// administrators cannot register a path on the control host as a repository.
func cloneRepository(v api.DeliverySourceInput) (string, error) {
	u, err := url.Parse(v.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawPath != "" || len(v.URL) > 2048 ||
		strings.ContainsAny(v.URL, "?#%\\ \t\r\n") || !strings.HasPrefix(v.URL, "https://") || v.ID < 0 || v.ID > 1<<53-1 ||
		v.Username != "" && (!gitLogin.MatchString(v.Username) || tokenPrefix.MatchString(v.Username)) {
		return "", access.ErrInvalid
	}
	path := strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), ".git")
	parts := strings.Split(path, "/")
	if len(parts) < 2 || !domain.Relative(path) {
		return "", access.ErrInvalid
	}
	return strings.Join(parts[len(parts)-2:], "/"), nil
}

func (s *Service) changeSource(ctx context.Context, tx *sql.Tx, a access.Subject, v api.DeliverySourceInput, remove bool, revision int64) error {
	space := a.Space
	if !domain.Alias(v.Name) {
		return access.ErrInvalid
	}
	if _, reserved := s.Origins.Lookup(space, v.Name); reserved {
		return access.ErrConflict
	}
	var project api.Project
	var err error
	if v.ProjectID != "" {
		project, err = s.authorize(ctx, tx, a, v.ProjectID, "delivery.sources")
		if err != nil {
			return err
		}
	}
	if remove {
		return insertedRevision(tx.ExecContext(ctx, `UPDATE delivery_origins SET enabled=0 WHERE space_id=? AND name=? AND enabled=1 AND project_id=?`, space, v.Name, v.ProjectID))
	}
	var repo string
	if strings.HasPrefix(v.URL, "https://") {
		if v.Fingerprint != "" || v.Algorithm != "" || v.Observation != "" || v.Address != "" {
			return access.ErrInvalid
		}
		repo, err = cloneRepository(v)
		if err != nil {
			return err
		}
	} else {
		in := api.GitObserve{ProjectID: v.ProjectID, Name: v.Name, URL: v.URL, Revision: revision}
		addr, err := gitAddress(in)
		if err != nil || v.Username != "" || v.ID < 0 || v.ID > 1<<53-1 || v.Fingerprint == "" || v.Algorithm == "" {
			return access.ErrInvalid
		}
		policy, err := s.gitPolicy(ctx, tx, a.Space)
		if err != nil {
			return err
		}
		identity := gitstore.SSHIdentity{Algorithm: v.Algorithm, Fingerprint: v.Fingerprint, Address: v.Address}
		if err = s.ConsumeImpact(ctx, tx, v.Observation, gitObservationAction, observedGit{in, project.Revision, identity, policy}); err != nil {
			return err
		}
		repo, v.Username = addr.Repository, addr.User
	}
	// Vault use is granted for git.<name>. Never redirect an old grant to a
	// different endpoint, even after an alias has been removed and re-added.
	return insertedRevision(tx.ExecContext(ctx, `INSERT INTO delivery_origins(space_id,name,url,repository,username,repo_id,enabled,project_id,algorithm,fingerprint,address)
 VALUES(?,?,?,?,?,?,1,?,?,?,?) ON CONFLICT(space_id,name) DO UPDATE SET enabled=1,username=excluded.username,repo_id=excluded.repo_id
 WHERE delivery_origins.url=excluded.url AND delivery_origins.project_id=excluded.project_id
 AND delivery_origins.algorithm=excluded.algorithm AND delivery_origins.fingerprint=excluded.fingerprint AND delivery_origins.address=excluded.address`, space, v.Name, v.URL, repo, v.Username, v.ID, v.ProjectID, v.Algorithm, v.Fingerprint, v.Address))
}

func (s *Service) changeRole(ctx context.Context, tx *sql.Tx, a access.Subject, v api.DeliveryHostInput, remove bool, revision int64) error {
	if v.NodeID == "" {
		return access.ErrInvalid
	}
	// An obsolete binding may always be revoked, even after a node retires.
	if remove {
		return hostpolicy.Remove(ctx, tx, a.Space, v.NodeID)
	}
	if !v.Build && !v.Deploy || s.Freeze == nil {
		return access.ErrInvalid
	}
	t, err := s.Freeze(ctx, tx, a, v.NodeID)
	if err != nil {
		return err
	}
	b := t.Binding
	if b.NodeID != v.NodeID || b.State != "trusted" || b.Trusted != b.Observed || b.Trusted.Fingerprint == "" {
		return access.ErrDenied
	}
	r := hostpolicy.Role{NodeID: v.NodeID, Build: v.Build, Host: hostpolicy.Host{
		Space: a.Space, User: b.User, Fingerprint: b.Trusted.Fingerprint, Revision: revision,
	}}
	if v.Deploy {
		r.Root, r.Stage, r.Probe = v.Root, v.Stage, v.Probe
		if r.Stage == "" {
			r.Stage = "test"
		}
	}
	return hostpolicy.Save(ctx, tx, s.installedRoles(), r)
}

func (s *Service) ApplySettings(ctx context.Context, in api.DeliverySettingsChange) (api.DeliverySettings, error) {
	var out api.DeliverySettings
	err := s.Run(ctx, "delivery.settings_apply", "platform.modules", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Bus.Require(ctx, tx, "delivery"); err != nil {
			return access.ErrDenied
		}
		if (in.Source == nil) == (in.Host == nil) || in.Revision < 0 {
			return access.ErrInvalid
		}
		// Serialize administrators' changes against the same space revision.
		var current int64
		if err := tx.QueryRowContext(ctx, "SELECT COALESCE((SELECT revision FROM delivery_settings WHERE space_id=?),0)", a.Space).Scan(&current); err != nil {
			return err
		}
		if current != in.Revision {
			return access.ErrConflict
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO delivery_settings(space_id,revision) VALUES(?,1)
     ON CONFLICT(space_id) DO UPDATE SET revision=revision+1`, a.Space); err != nil {
			return err
		}
		var err error
		var action, target, project string
		if in.Source != nil {
			action, target = "delivery.git_source", in.Source.Name
			project = in.Source.ProjectID
			err = s.changeSource(ctx, tx, a, *in.Source, in.Remove, current)
		} else {
			action, target = "delivery.host_role", in.Host.NodeID
			err = s.changeRole(ctx, tx, a, *in.Host, in.Remove, current+1)
		}
		if err != nil {
			return err
		}
		if in.Remove {
			action += "_remove"
		}
		if err = s.Audit(ctx, tx, a, action, target); err != nil {
			return err
		}
		out, err = s.settings(ctx, tx, a, project)
		return err
	})
	if err != nil {
		return api.DeliverySettings{}, err
	}
	return out, nil
}
