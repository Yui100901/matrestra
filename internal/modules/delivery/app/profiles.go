package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/hostpolicy"
	sshexec "github.com/Yui100901/matrestra/internal/platform/remote"
	"golang.org/x/crypto/ssh"
)

type Machines struct {
	Transfer func(sshexec.Session, runner.Transfer) (runner.Receipt, error)
	Use      func(context.Context, *sql.Tx, access.Subject, api.ProjectUse) error
	Freeze   func(context.Context, *sql.Tx, access.Subject, string) (remote.Target, error)
	Connect  func(context.Context, access.Subject, remote.Target, func(context.Context, *sql.Tx) error, func(*ssh.Client) error) error
	Builders []domain.Builder
	Hosts    []domain.Host
}

type profile struct {
	Definition api.BuildProfile
	Binding    api.SSHBinding
}
type change struct {
	Profile         profile
	Actor           access.Subject
	ProjectRevision int64
	Use             api.VaultUse
}

func (s *Service) machine(ctx context.Context, tx *sql.Tx, a access.Subject, v api.ProjectUse) (remote.Target, error) {
	if s.Use == nil || s.Freeze == nil || s.Connect == nil || v.Purpose != "AUTOMATE" || v.Field != "summary" {
		return remote.Target{}, access.ErrDenied
	}
	if err := s.Use(ctx, tx, a, v); err != nil {
		return remote.Target{}, err
	}
	return s.Freeze(ctx, tx, a, v.Target)
}
func (s *Service) builder(ctx context.Context, tx *sql.Tx, a access.Subject, v api.ProjectUse) (remote.Target, error) {
	t, err := s.machine(ctx, tx, a, v)
	if err != nil {
		return t, err
	}
	build, _, err := hostpolicy.Resolve(ctx, tx, s.installedRoles(), a.Space, v.Target, t.Binding.Trusted.Fingerprint, t.Binding.User)
	if err != nil {
		return remote.Target{}, err
	}
	if t.Binding.User == "root" || !build {
		return remote.Target{}, access.ErrDenied
	}
	return t, nil
}

func currentProfile(ctx context.Context, tx *sql.Tx, space, id string) (profile, error) {
	var v profile
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT snapshot FROM delivery_profiles WHERE space_id=? AND id=? ORDER BY revision DESC LIMIT 1", space, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return v, access.ErrConflict
	}
	if err != nil {
		return v, err
	}
	if err = json.Unmarshal(raw, &v); err != nil {
		return v, err
	}
	if id != v.Definition.ID || !domain.ValidProfile(v.Definition) {
		return profile{}, access.ErrConflict
	}
	return v, nil
}

func (s *Service) inspectBuild(ctx context.Context, tx *sql.Tx, a access.Subject, v api.BuildProfile) (change, error) {
	var c change
	if !domain.ValidProfile(v) {
		return c, access.ErrInvalid
	}
	p, err := s.authorize(ctx, tx, a, v.ProjectID, "delivery.configure")
	if err != nil {
		return c, err
	}
	v.Aliases = nil // Never let a client redirect an existing alias.
	if v.ID != "" {
		old, err := currentProfile(ctx, tx, a.Space, v.ID)
		if err != nil {
			return c, err
		}
		if old.Definition.ProjectID != v.ProjectID || old.Definition.Revision != v.Revision {
			return c, access.ErrConflict
		}
		previous := domain.OutputAliases(old.Definition)
		v.Aliases = &previous
	}
	aliases := domain.OutputAliases(v)
	if aliases.Artifact != "" {
		v.Aliases = &aliases
	} else {
		v.Aliases = nil
	}
	t, err := s.builder(ctx, tx, a, v.Machine)
	if err != nil {
		return c, err
	}
	return change{Profile: profile{Definition: v, Binding: t.Binding}, Actor: a, ProjectRevision: p.Revision, Use: t.Reference}, nil
}

// First revisions use a form-scoped creation ID when supplied. Replaying a
// lost response must not create another resource or replace its first row.
func insertedRevision(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return access.ErrConflict
	}
	return nil
}

func (s *Service) PreviewBuild(ctx context.Context, in api.BuildProfile) (api.BuildHost, error) {
	var out api.BuildHost
	err := s.Run(ctx, "delivery.configure_preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		c, err := s.inspectBuild(ctx, tx, a, in)
		if err != nil {
			return err
		}
		b := c.Profile.Binding
		out = api.BuildHost{User: b.User, Fingerprint: b.Trusted.Fingerprint, Revision: b.Revision, CredentialVersion: b.Version}
		return nil
	})
	return out, err
}

func (s *Service) ReviewBuild(ctx context.Context, in api.BuildReview) (api.Ticket, error) {
	return s.Acknowledge(ctx, "delivery.configure", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.inspectBuild(ctx, tx, a, in.Profile)
	})
}
func (s *Service) ApplyBuild(ctx context.Context, in api.BuildApply) (api.BuildProfile, error) {
	var out api.BuildProfile
	err := s.Run(ctx, "delivery.configure", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		c, err := s.inspectBuild(ctx, tx, a, in.Profile)
		if err != nil {
			return err
		}
		out = c.Profile.Definition
		if out.ID != "" || in.Token != "" {
			if in.RequestID != "" {
				return access.ErrInvalid
			}
			if err = s.ConsumeImpact(ctx, tx, in.Token, "delivery.configure", c); err != nil {
				return err
			}
		}
		if out.ID == "" {
			out.ID, err = access.CreationID(a, "delivery.configure", in.RequestID)
			if err != nil {
				return err
			}
		}
		out.Revision++
		c.Profile.Definition = out
		raw, err := json.Marshal(c.Profile)
		if err != nil {
			return err
		}
		if err = insertedRevision(tx.ExecContext(ctx, "INSERT INTO delivery_profiles(space_id,project_id,id,revision,snapshot) VALUES(?,?,?,?,?) ON CONFLICT(space_id,id,revision) DO NOTHING", a.Space, out.ProjectID, out.ID, out.Revision, raw)); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "delivery.configure", out.ID+"."+strconv.FormatInt(out.Revision, 10))
	})
	if err != nil {
		return api.BuildProfile{}, err
	}
	return out, nil
}

func (s *Service) Builds(ctx context.Context, in api.ProjectRef) (api.BuildPage, error) {
	out := api.BuildPage{Profiles: []api.BuildProfile{}, Recent: []api.BuildResult{}}
	err := s.LocalRead(ctx, "delivery.builds", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.authorize(ctx, tx, a, in.ID, ""); err != nil {
			return err
		}
		sc := projects.Scope(in.ID)
		out.CanConfigure = s.Demand(ctx, tx, "delivery.configure", sc) == nil
		out.CanBuild = s.Demand(ctx, tx, "delivery.build", sc) == nil
		if !out.CanBuild && !out.CanConfigure {
			return nil
		}
		rows, err := tx.QueryContext(ctx, `SELECT snapshot FROM delivery_profiles p WHERE space_id=? AND project_id=? AND revision=(SELECT MAX(revision) FROM delivery_profiles WHERE space_id=p.space_id AND id=p.id) ORDER BY id`, a.Space, in.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var raw []byte
			var v profile
			if err := rows.Scan(&raw); err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &v); err != nil {
				return err
			}
			if !out.CanConfigure {
				v.Definition.Script = ""
			}
			if s.Use != nil && s.Use(ctx, tx, a, v.Definition.Machine) == nil {
				out.Profiles = append(out.Profiles, v.Definition)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if !out.CanBuild {
			return nil
		}
		results, err := tx.QueryContext(ctx, "SELECT result FROM delivery_builds WHERE space_id=? AND project_id=? ORDER BY started_at DESC,id LIMIT 50", a.Space, in.ID)
		if err != nil {
			return err
		}
		defer results.Close()
		for results.Next() {
			var raw []byte
			var v api.BuildResult
			if err := results.Scan(&raw); err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &v); err != nil {
				return err
			}
			if slices.ContainsFunc(out.Profiles, func(p api.BuildProfile) bool { return p.ID == v.ProfileID && p.Machine.Target == v.NodeID }) {
				out.Recent = append(out.Recent, v)
			}
		}
		return results.Err()
	})
	if err != nil {
		return api.BuildPage{}, err
	}
	return out, nil
}
