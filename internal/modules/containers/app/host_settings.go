package app

import (
	"context"
	"database/sql"
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"golang.org/x/crypto/ssh"
	"time"
)

func (s *Service) dockerMachine(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.ContainerTarget) (remote.Target, error) {
	var none remote.Target
	if _, err := s.read(ctx, tx, a, ref.ProjectID); err != nil {
		return none, err
	}
	for _, point := range []string{"containers.bind", "delivery.targets"} {
		if err := s.Background(ctx, tx, a, point, projects.Scope(ref.ProjectID)); err != nil {
			return none, err
		}
	}
	v, m, err := s.Delivery.VerifiedTarget(ctx, tx, a, ref.ProjectID, ref.TargetID, ref.Revision, api.GraphRef{})
	if err != nil {
		return none, err
	}
	if m.Binding.User == "root" || m.Binding.Trusted.Fingerprint != v.Fingerprint || m.Binding.NodeID != v.Machine.Target || v.Stage != "test" && (v.Stage != "production" || !v.Probe) {
		return none, access.ErrDenied
	}
	return m, nil
}
func (s *Service) dockerAdmission(ctx context.Context, tx *sql.Tx, a access.Subject, e api.DockerEndpoint) (remote.Target, error) {
	t, err := s.dockerMachine(ctx, tx, a, e.Target)
	if err != nil {
		return t, err
	}
	if e.Fingerprint != t.Binding.Trusted.Fingerprint || !engineID.MatchString(e.Engine) || !domain.Platform(e.Platform) {
		return t, access.ErrConflict
	}
	for _, p := range s.Policies {
		if p.Fingerprint == e.Fingerprint || p.Engine == e.Engine {
			return t, access.ErrConflict
		}
	}
	var taken bool
	err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM containers_hosts WHERE engine=? OR fingerprint=?)", e.Engine, e.Fingerprint).Scan(&taken)
	if taken {
		return t, access.ErrConflict
	}
	return t, err
}

func (s *Service) DetectDocker(ctx context.Context, ref api.ContainerTarget) (api.DockerBinding, error) {
	var out api.DockerBinding
	var a access.Subject
	var target remote.Target
	err := s.Run(ctx, "containers.detect", "", func(ctx context.Context, tx *sql.Tx, actor access.Subject) error {
		var err error
		a = actor
		target, err = s.dockerMachine(ctx, tx, a, ref)
		if err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "containers.detect", ref.TargetID)
	})
	if err != nil {
		return out, err
	}
	guard := func(ctx context.Context, tx *sql.Tx) error {
		m, err := s.dockerMachine(ctx, tx, a, ref)
		if err != nil {
			return err
		}
		if m != target {
			return access.ErrConflict
		}
		return nil
	}
	call, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	err = s.Discover(call, a, target, guard, func(c *ssh.Client) error {
		id, err := engine.Discover(call, c.DialContext)
		if err != nil {
			return access.ErrConflict
		}
		out.Endpoint = api.DockerEndpoint{Target: ref, Fingerprint: target.Binding.Trusted.Fingerprint, Platform: id.Platform, Engine: id.ID}
		return nil
	})
	if err != nil {
		return api.DockerBinding{}, err
	}
	ticket, err := s.Acknowledge(ctx, "containers.bind", "", func(ctx context.Context, tx *sql.Tx, actor access.Subject) (any, error) {
		if actor != a {
			return nil, access.ErrDenied
		}
		m, err := s.dockerAdmission(ctx, tx, actor, out.Endpoint)
		if err != nil {
			return nil, err
		}
		if m != target {
			return nil, access.ErrConflict
		}
		return out.Endpoint, nil
	})
	if err != nil {
		return api.DockerBinding{}, err
	}
	out.Token = ticket.Token
	return out, nil
}
func (s *Service) BindDocker(ctx context.Context, in api.DockerBinding) (api.Done, error) {
	err := s.Run(ctx, "containers.bind", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		e := in.Endpoint
		if _, err := s.dockerAdmission(ctx, tx, a, e); err != nil {
			return err
		}
		if err := s.ConsumeImpact(ctx, tx, in.Token, "containers.bind", e); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO containers_hosts(space_id,project_id,fingerprint,engine,platform) VALUES(?,?,?,?,?)", a.Space, e.Target.ProjectID, e.Fingerprint, e.Engine, e.Platform); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "containers.bind", e.Target.TargetID)
	})
	return api.Done{OK: err == nil}, err
}
