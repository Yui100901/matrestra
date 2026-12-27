package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/modules/containers/registry"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type Registry struct {
	ID         string `json:"id"`
	Host       string `json:"host"`
	Repository string `json:"repository"`
	Username   string `json:"username"`
	CAFile     string `json:"caFile"`
	Credential string `json:"credential"`
	Version    int64  `json:"version"`
	PrivateIP  string `json:"privateIp,omitempty"`
	managed    bool
	inherited  bool
	ca         []byte
}

func (r Registry) server() registry.Server {
	return registry.Server{Host: r.Host, Repository: r.Repository, Username: r.Username, CA: r.ca, Managed: r.managed, PrivateIP: r.PrivateIP}
}

type Policy struct {
	Space       string    `json:"space"`
	Project     string    `json:"project"`
	Fingerprint string    `json:"fingerprint"`
	Engine      string    `json:"engine"`
	Socket      string    `json:"socket"`
	Platform    string    `json:"platform"`
	Revision    int64     `json:"revision"`
	Registry    *Registry `json:"registry,omitempty"`
	serverUser  string
	ssh         api.SSHRef
	Server      *api.ServerDockerConfig `json:"server,omitempty"`
}

var (
	fingerprint = regexp.MustCompile(`^SHA256:[a-zA-Z0-9+/]{43}$`)
	engineID    = regexp.MustCompile(`^[A-Za-z0-9:-]{8,128}$`)
	object      = regexp.MustCompile(`^[A-Z2-7]{26}$`)
)

func (p Policy) stamp() string {
	b, _ := json.Marshal(p)
	if p.Registry != nil {
		b = append(b, p.Registry.ca...)
	}
	return domain.Sum(b)
}

// Operators dedicate one daemon to one project. A registry reference ID
// identifies exactly one origin, repository, identity and CA in a space.
func Policies(raw string) ([]Policy, error) {
	if raw == "" {
		return nil, nil
	}
	fail := errors.New("invalid container host policy")
	var list []Policy
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if !json.Valid([]byte(raw)) || d.Decode(&list) != nil || list == nil {
		return nil, fail
	}
	for i, p := range list {
		if p.Server != nil || p.Space == "" || p.Project == "" || !fingerprint.MatchString(p.Fingerprint) || !engineID.MatchString(p.Engine) ||
			!engine.ValidSocket(p.Socket) || !domain.Platform(p.Platform) || p.Revision < 1 {
			return nil, fail
		}
		r := p.Registry
		for _, prior := range list[:i] {
			if prior.Engine == p.Engine || prior.Fingerprint == p.Fingerprint {
				return nil, fail
			}
			if r != nil && prior.Space == p.Space && prior.Registry != nil && r.ID == prior.Registry.ID {
				a, _ := json.Marshal(prior.Registry)
				b, _ := json.Marshal(r)
				if string(a) != string(b) {
					return nil, fail
				}
			}
		}
		if r == nil {
			continue
		}
		if !domain.Name.MatchString(r.ID) || strings.HasPrefix(r.ID, managedPrefix) || r.PrivateIP != "" || len("registry."+r.ID) > 128 || !object.MatchString(r.Credential) || r.Version < 1 {
			return nil, fail
		}
		if r.CAFile != "" {
			if !filepath.IsAbs(r.CAFile) {
				return nil, fail
			}
			b, err := os.ReadFile(r.CAFile)
			if err != nil || len(b) == 0 || len(b) > domain.MaxMeta {
				return nil, fail
			}
			r.ca = b
		}
		test, err := registry.Open(r.server(), func(context.Context) error { return access.ErrDenied })
		if err != nil {
			return nil, fail
		}
		test.Close()
	}
	return list, nil
}

func (s *Service) host(ctx context.Context, tx *sql.Tx, space string, t api.DeployTarget) (api.ContainerHost, Policy, error) {
	if t.Machine.Target != "" && s.Freeze != nil {
		stored, err := serverSetting(ctx, tx, space, t.Machine.Target)
		if err != nil {
			return api.ContainerHost{}, Policy{}, err
		}
		if stored.Config.Revision != 0 {
			if stored.Fingerprint != t.Fingerprint || stored.Config.ProjectID != t.ProjectID {
				return api.ContainerHost{}, Policy{}, access.ErrDenied
			}
			return s.serverHost(ctx, tx, space, stored, api.ContainerTarget{ProjectID: t.ProjectID, TargetID: t.ID, Revision: t.Revision}, t.Name, t.Stage, t.CredentialVersion)
		}
	}
	policies := s.Policies
	var db Policy
	err := tx.QueryRowContext(ctx, "SELECT project_id,engine,platform FROM containers_hosts WHERE space_id=? AND fingerprint=?", space, t.Fingerprint).Scan(&db.Project, &db.Engine, &db.Platform)
	if err == nil {
		for _, p := range policies {
			if p.Fingerprint == t.Fingerprint || p.Engine == db.Engine {
				return api.ContainerHost{}, Policy{}, access.ErrConflict
			}
		}
		db.Space, db.Fingerprint, db.Socket, db.Revision = space, t.Fingerprint, "/var/run/docker.sock", 1
		policies = []Policy{db}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return api.ContainerHost{}, Policy{}, err
	}
	for _, p := range policies {
		if p.Space != space || p.Project != t.ProjectID || p.Fingerprint != t.Fingerprint {
			continue
		}
		if t.Stage == "test" && p.Registry == nil {
			if err := loadRegistry(ctx, tx, &p); err != nil {
				return api.ContainerHost{}, Policy{}, err
			}
		}
		h := api.ContainerHost{
			ContainerTarget: api.ContainerTarget{ProjectID: t.ProjectID, TargetID: t.ID, Revision: t.Revision},
			Name:            t.Name, Stage: t.Stage, Fingerprint: p.Fingerprint, Platform: p.Platform, Engine: p.Engine, PolicyRevision: p.Revision, CredentialVersion: t.CredentialVersion,
		}
		if t.Stage == "test" && p.Registry != nil {
			h.Registry = p.Registry.Host + "/" + p.Registry.Repository
			h.RegistryVersion = p.Registry.Version
		}
		return h, p, nil
	}
	return api.ContainerHost{}, Policy{}, access.ErrDenied
}
