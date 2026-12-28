package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

var composeKey = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_]{0,127}$")

func validManifest(m api.ComposeManifest) bool {
	if len(m.Services) == 0 || len(m.Services) > 16 {
		return false
	}
	// Exercise exactly the same engine validation as dispatch without reading
	// credentials, contacting a server or accepting raw Compose expressions.
	images, vars := map[string]string{}, map[string]string{}
	for i, svc := range m.Services {
		images["image"+strconv.Itoa(i+1)] = domain.Sum(nil)
		for _, e := range svc.Environment {
			vars[e.Variable] = "example"
		}
	}
	_, err := resolveCompose(m, images, vars, strings.Repeat("A", 26), "", nil)
	return err == nil
}

func resolveCompose(m api.ComposeManifest, args, vars map[string]string, op, user string, previous []engine.ComposeInstance) (engine.ComposePlan, error) {
	p := engine.ComposePlan{Project: m.ProjectID, Stack: m.Name, Operation: op, RuntimeUser: user, Previous: previous}
	for i, svc := range m.Services {
		v := engine.ComposeService{Name: svc.Name, Container: svc.Container, Image: args["image"+strconv.Itoa(i+1)], Ports: svc.Ports, Volumes: svc.Volumes, ReadOnly: svc.ReadOnly, NetworkMode: svc.NetworkMode, Depends: map[string]string{}}
		for _, d := range svc.Depends {
			if v.Depends[d.Name] != "" {
				return p, access.ErrInvalid
			}
			v.Depends[d.Name] = "service_started"
			if d.Healthy {
				v.Depends[d.Name] = "service_healthy"
			}
		}
		seen := map[string]bool{}
		for _, e := range svc.Environment {
			value, ok := vars[e.Variable]
			if !ok || seen[e.Name] || !composeKey.MatchString(e.Name) || !composeKey.MatchString(e.Variable) {
				return p, access.ErrInvalid
			}
			seen[e.Name] = true
			v.Environment = append(v.Environment, e.Name+"="+value)
		}
		p.Services = append(p.Services, v)
	}
	for i := len(m.Services) + 1; i <= 16; i++ {
		if args["image"+strconv.Itoa(i)] != "" {
			return p, access.ErrInvalid
		}
	}
	if !p.Valid() {
		return p, access.ErrInvalid
	}
	return p, nil
}

// The stored object contains an ordered service definition with variable
// names, never resolved environment values, raw YAML or private credentials.
func getManifest(ctx context.Context, tx *sql.Tx, space string, q api.ComposeRef) (api.ComposeManifest, error) {
	var m api.ComposeManifest
	if !domain.Digest(q.ID) {
		return m, access.ErrInvalid
	}
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT manifest FROM containers_manifests WHERE space_id=? AND project_id=? AND id=?", space, q.ProjectID, q.ID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return m, access.ErrConflict
	}
	if err != nil {
		return m, err
	}
	if domain.Sum(raw) != q.ID || json.Unmarshal(raw, &m) != nil || m.ProjectID != q.ProjectID || !validManifest(m) {
		return api.ComposeManifest{}, access.ErrConflict
	}
	return m, nil
}

func (s *Service) ComposeManifest(ctx context.Context, q api.ComposeRef) (api.ComposeManifest, error) {
	var m api.ComposeManifest
	err := s.LocalRead(ctx, "containers.compose_manifest", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.read(ctx, tx, a, q.ProjectID); err != nil {
			return err
		}
		var err error
		m, err = getManifest(ctx, tx, a.Space, q)
		return err
	})
	return m, err
}

func (s *Service) FreezeCompose(ctx context.Context, m api.ComposeManifest) (api.ComposeRef, error) {
	if !validManifest(m) {
		return api.ComposeRef{}, access.ErrInvalid
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return api.ComposeRef{}, err
	}
	q := api.ComposeRef{ProjectID: m.ProjectID, ID: domain.Sum(raw)}
	err = s.Run(ctx, "containers.compose_freeze", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.read(ctx, tx, a, q.ProjectID); err != nil {
			return err
		}
		for _, point := range []string{"containers.image", "containers.control"} {
			if err := s.Demand(ctx, tx, point, projects.Scope(q.ProjectID)); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO containers_manifests(space_id,project_id,id,manifest) VALUES(?,?,?,?) ON CONFLICT(space_id,project_id,id) DO NOTHING", a.Space, q.ProjectID, q.ID, raw); err != nil {
			return err
		}
		var prior []byte
		if err := tx.QueryRowContext(ctx, "SELECT manifest FROM containers_manifests WHERE space_id=? AND project_id=? AND id=?", a.Space, q.ProjectID, q.ID).Scan(&prior); err != nil {
			return err
		}
		if !bytes.Equal(raw, prior) {
			return access.ErrConflict
		}
		return s.Audit(ctx, tx, a, "containers.compose_freeze", q.ID)
	})
	if err != nil {
		return api.ComposeRef{}, err
	}
	return q, nil
}
