package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/hostpolicy"
)

type destination struct {
	Target  api.DeployTarget
	Binding api.SSHBinding
	Policy  domain.Host
}
type targetChange struct {
	Actor           access.Subject
	Destination     destination
	ProjectRevision int64
	Reference       api.VaultUse
	Plans           []string
	Releases        []api.ReleaseRef
}

func (s *Service) destination(ctx context.Context, tx *sql.Tx, a access.Subject, c api.DeployConfig) (destination, remote.Target, error) {
	t, err := s.machine(ctx, tx, a, c.Machine)
	if err != nil {
		return destination{}, t, err
	}
	_, policy, err := hostpolicy.Resolve(ctx, tx, s.installedRoles(), a.Space, c.Machine.Target, t.Binding.Trusted.Fingerprint, t.Binding.User)
	if err != nil {
		return destination{}, t, err
	}
	if policy.Stage != "" {
		p := domain.Host(policy)
		return destination{Target: p.Target(c, t.Binding), Binding: t.Binding, Policy: p}, t, nil
	}
	return destination{}, t, access.ErrDenied
}
func loadDestination(ctx context.Context, tx *sql.Tx, space, id string) (destination, error) {
	var dst destination
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT snapshot FROM delivery_targets WHERE space_id=? AND id=? ORDER BY revision DESC LIMIT 1", space, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return dst, access.ErrConflict
	}
	if err != nil {
		return dst, err
	}
	if json.Unmarshal(raw, &dst) != nil || dst.Target.ID != id || !domain.ValidTarget(dst.Target.DeployConfig) {
		return destination{}, access.ErrConflict
	}
	return dst, nil
}
func (s *Service) inspectTarget(ctx context.Context, tx *sql.Tx, a access.Subject, c api.DeployConfig) (targetChange, error) {
	var out targetChange
	if !domain.ValidTarget(c) {
		return out, access.ErrInvalid
	}
	p, err := s.authorize(ctx, tx, a, c.ProjectID, "delivery.targets")
	if err != nil {
		return out, err
	}
	if _, err = s.authorize(ctx, tx, a, c.ProjectID, "delivery.artifacts"); err != nil {
		return out, err
	}
	if c.ID != "" {
		old, err := loadDestination(ctx, tx, a.Space, c.ID)
		if err != nil {
			return out, err
		}
		if old.Target.ProjectID != c.ProjectID || old.Target.Revision != c.Revision {
			return out, access.ErrConflict
		}
	}
	d, t, err := s.destination(ctx, tx, a, c)
	if err != nil {
		return out, err
	}
	out = targetChange{Actor: a, Destination: d, ProjectRevision: p.Revision, Reference: t.Reference}
	if c.ID == "" {
		return out, nil
	}
	// Pending test plans and production requests are pinned to this exact
	// version. Bind their identities privately, expose only counts.
	now := s.Bus.Now().UnixMilli()
	rows, err := tx.QueryContext(ctx, `SELECT id,0,NULL FROM delivery_plans
 WHERE space_id=? AND expires_at>? AND json_extract(CAST(snapshot AS TEXT),'$.target.id')=?
 AND json_extract(CAST(snapshot AS TEXT),'$.target.revision')=?
 UNION ALL SELECT id,revision,snapshot FROM delivery_releases
 WHERE space_id=? AND project_id=? AND expires_at>? AND state IN ('preview','pending','approved')
 ORDER BY 1,2`, a.Space, now, c.ID, c.Revision, a.Space, c.ProjectID, now)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		ref := api.ReleaseRef{ProjectID: c.ProjectID}
		var raw []byte
		if err = rows.Scan(&ref.ID, &ref.Revision, &raw); err != nil {
			return out, err
		}
		if raw == nil {
			out.Plans = append(out.Plans, ref.ID)
			continue
		}
		// Parse only the referenced revisions in each live release. A release
		// that uses this target more than once counts as a single decision.
		var frozen struct {
			api.ReleaseRef
			Steps []struct{ Target api.DeployConfig }
		}
		if json.Unmarshal(raw, &frozen) != nil || frozen.ReleaseRef != ref || len(frozen.Steps) == 0 {
			return targetChange{}, access.ErrConflict
		}
		for _, step := range frozen.Steps {
			if step.Target.ID == c.ID && step.Target.Revision == c.Revision {
				out.Releases = append(out.Releases, ref)
				break
			}
		}
	}
	return out, rows.Err()
}

func (s *Service) PreviewTarget(ctx context.Context, in api.DeployConfig) (api.TargetImpact, error) {
	var out api.TargetImpact
	err := s.Run(ctx, "delivery.targets_preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		c, err := s.inspectTarget(ctx, tx, a, in)
		if err != nil {
			return err
		}
		out = api.TargetImpact{Target: c.Destination.Target, User: c.Destination.Binding.User, Plans: len(c.Plans), Releases: len(c.Releases)}
		return nil
	})
	return out, err
}
func (s *Service) ReviewTarget(ctx context.Context, in api.TargetReview) (api.Ticket, error) {
	return s.Acknowledge(ctx, "delivery.targets", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.inspectTarget(ctx, tx, a, in.Config)
	})
}
func (s *Service) ApplyTarget(ctx context.Context, in api.TargetApply) (api.DeployTarget, error) {
	var out api.DeployTarget
	err := s.Run(ctx, "delivery.targets", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		c, err := s.inspectTarget(ctx, tx, a, in.Config)
		if err != nil {
			return err
		}
		out = c.Destination.Target
		if out.ID != "" || in.Token != "" {
			if in.RequestID != "" {
				return access.ErrInvalid
			}
			if err = s.ConsumeImpact(ctx, tx, in.Token, "delivery.targets", c); err != nil {
				return err
			}
		}
		if out.ID == "" {
			out.ID, err = access.CreationID(a, "delivery.targets", in.RequestID)
			if err != nil {
				return err
			}
		}
		out.Revision++
		c.Destination.Target = out
		raw, err := json.Marshal(c.Destination)
		if err != nil {
			return err
		}
		if err = insertedRevision(tx.ExecContext(ctx, "INSERT INTO delivery_targets(space_id,project_id,id,revision,snapshot) VALUES(?,?,?,?,?) ON CONFLICT(space_id,id,revision) DO NOTHING", a.Space, out.ProjectID, out.ID, out.Revision, raw)); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "delivery.targets", out.ID+"."+strconv.FormatInt(out.Revision, 10))
	})
	if err != nil {
		return api.DeployTarget{}, err
	}
	return out, nil
}
func (s *Service) Targets(ctx context.Context, in api.ProjectRef) (api.TargetPage, error) {
	out := api.TargetPage{Targets: []api.DeployTarget{}}
	err := s.Run(ctx, "delivery.targets", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.authorize(ctx, tx, a, in.ID, "delivery.artifacts"); err != nil {
			return err
		}
		sc := projects.Scope(in.ID)
		out.CanConfigure = s.Demand(ctx, tx, "delivery.targets", sc) == nil
		var err error
		out.Services, err = projectServices(ctx, tx, a.Space, in.ID)
		if err != nil {
			return err
		}
		out.CanExecute = s.Demand(ctx, tx, "delivery.execute", sc) == nil
		out.CanDeploy = s.Demand(ctx, tx, "delivery.deploy", sc) == nil
		out.CanReconcile = s.Demand(ctx, tx, "delivery.reconcile", sc) == nil
		rows, err := tx.QueryContext(ctx, `SELECT snapshot FROM delivery_targets p WHERE space_id=? AND project_id=? AND revision=(SELECT MAX(revision) FROM delivery_targets WHERE space_id=p.space_id AND id=p.id) ORDER BY id`, a.Space, in.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var raw []byte
			var v destination
			if err := rows.Scan(&raw); err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &v); err != nil {
				return err
			}
			if s.Use != nil && s.Use(ctx, tx, a, v.Target.Machine) == nil {
				out.Targets = append(out.Targets, v.Target)
			}
		}
		return rows.Err()
	})
	if err != nil {
		return api.TargetPage{}, err
	}
	return out, nil
}
