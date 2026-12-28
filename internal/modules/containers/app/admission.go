package app

import (
	"context"
	"database/sql"
	"strings"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type binding struct {
	Compose                   bool
	ArchivePath, ArchiveRoot  string
	ArchiveRevision           int64
	ControlStamp              string
	Host                      api.ContainerHost
	Actor                     access.Subject
	Machine                   remote.Target
	ProjectRevision           int64
	Policy, Grant, Permission string
	Graph                     api.GraphRef
	Registry                  api.VaultUse
	RuntimeUser               string
}

func (s *Service) read(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (api.Project, error) {
	if err := s.Bus.Require(ctx, tx, "containers"); err != nil {
		return api.Project{}, access.ErrDenied
	}
	for _, point := range []string{"projects.read", "delivery.read", "delivery.artifacts", "containers.read"} {
		if err := s.Background(ctx, tx, a, point, projects.Scope(id)); err != nil {
			return api.Project{}, err
		}
	}
	return s.Project(ctx, tx, a.Space, id)
}

func projectChecks(id string, points ...string) []access.ObjectCheck {
	checks := []access.ObjectCheck{}
	for _, point := range append([]string{"projects.read", "delivery.read", "delivery.artifacts", "containers.read"}, points...) {
		checks = append(checks, access.ObjectCheck{Point: point, Target: projects.Scope(id)})
	}
	return checks
}

func (s *Service) bind(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.ContainerTarget, point string, g api.GraphRef, registry bool) (binding, Policy, error) {
	return s.bindGraph(ctx, tx, a, ref, point, g, registry, false)
}

func (s *Service) bindGraph(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.ContainerTarget, point string, g api.GraphRef, registry, compose bool) (binding, Policy, error) {
	var b binding
	if compose && (ref.ProjectID == "" || g.ID == "" || g.Version < 1 || registry || point != "containers.image" && point != "containers.control") {
		return b, Policy{}, access.ErrDenied
	}
	if strings.HasPrefix(ref.TargetID, serverPrefix) {
		if compose {
			return b, Policy{}, access.ErrDenied
		}
		return s.bindServer(ctx, tx, a, ref, point, g, registry)
	}
	// Do not reveal whether an inaccessible target or revision exists.
	project, err := s.read(ctx, tx, a, ref.ProjectID)
	if err != nil {
		return b, Policy{}, err
	}
	v, machine, err := s.Delivery.VerifiedTarget(ctx, tx, a, ref.ProjectID, ref.TargetID, ref.Revision, g)
	if err != nil {
		return b, Policy{}, err
	}
	if v.ProjectID != ref.ProjectID || v.Stage != "test" && v.Stage != "production" ||
		machine.Binding.Trusted.Fingerprint != v.Fingerprint ||
		machine.Binding.NodeID != v.Machine.Target || v.Machine.ProjectID != v.ProjectID {
		return b, Policy{}, access.ErrDenied
	}
	host, p, err := s.host(ctx, tx, a.Space, v)
	if err != nil {
		return b, p, err
	}
	if p.Server != nil && p.ssh != machine.Binding.SSHRef {
		return b, p, access.ErrConflict
	}
	if !permitted(p, point, machine.Binding.User) {
		return b, p, access.ErrDenied
	}
	points := []string{}
	if point != "containers.read" {
		points = append(points, point)
	}
	if v.Stage == "production" {
		// Only a managed stack may release to a verified production
		// service. Independent engine targets cannot satisfy that scope.
		if (g.ID != "" && !compose) || registry || !v.Probe {
			return b, p, access.ErrDenied
		}
		if point != "containers.read" {
			if a.Person == "" {
				return b, p, access.ErrDenied
			}
			points = append(points, "delivery.execute")
		}
	}
	if compose && v.Stage == "test" {
		points = append(points, "delivery.deploy")
	}
	checks := projectChecks(v.ProjectID, points...)
	node := nodes.Scope(api.Node{ID: machine.Binding.NodeID, Kind: "server"})
	for _, permission := range []string{"nodes.read", "ssh.read", "ssh.use"} {
		checks = append(checks, access.ObjectCheck{Point: permission, Target: node})
	}
	link := v.Machine
	checks = append(checks, access.ObjectCheck{Point: "projects.automate", Target: projects.Reference(link.ProjectID, link.Environment, link.Target, link.Reference)}, access.ObjectCheck{Point: "vault.use"})
	stamp, err := s.GrantStamp(ctx, tx, a, checks...)
	if err != nil {
		return b, p, err
	}
	b = binding{Compose: compose, Host: host, Actor: a, Machine: machine, ProjectRevision: project.Revision, Grant: stamp, Policy: p.stamp(), Permission: point, Graph: g}
	if p.Server != nil {
		b.RuntimeUser = p.Server.RuntimeUser
	}
	if registry {
		err = s.registryGrant(ctx, tx, &b, p)
	}
	return b, p, err
}

func (s *Service) recheck(ctx context.Context, tx *sql.Tx, b binding) (Policy, error) {
	if b.Host.TargetID == "" && b.Registry.Target != "" {
		live, p, err := s.projectRegistry(ctx, tx, b.Actor, b.Host.ContainerTarget, true)
		if err != nil {
			return Policy{}, err
		}
		if live != b {
			return Policy{}, access.ErrConflict
		}
		return p, nil
	}
	live, p, err := s.bindGraph(ctx, tx, b.Actor, b.Host.ContainerTarget, b.Permission, b.Graph, b.Registry.Target != "", b.Compose)
	if err != nil {
		return Policy{}, err
	}
	if b.ControlStamp != "" {
		if err = s.withControl(ctx, tx, &live); err != nil {
			return Policy{}, err
		}
	}
	if b.ArchivePath != "" {
		if err = s.destination(ctx, tx, &live, b.ArchivePath); err != nil {
			return Policy{}, err
		}
	}
	if live != b {
		return Policy{}, access.ErrConflict
	}
	return p, nil
}

func (s *Service) guard(b binding) Guard {
	return func(ctx context.Context, tx *sql.Tx) error { _, err := s.recheck(ctx, tx, b); return err }
}
