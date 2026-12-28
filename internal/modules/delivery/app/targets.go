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
	var removed bool
	err := tx.QueryRowContext(ctx, "SELECT snapshot,removed FROM delivery_targets WHERE space_id=? AND id=? ORDER BY revision DESC LIMIT 1", space, id).Scan(&raw, &removed)
	if errors.Is(err, sql.ErrNoRows) || removed {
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
	if !domain.ValidTarget(c) || c.Remove && c.ID == "" {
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
		if old.Target.ProjectID != c.ProjectID || old.Target.Revision != c.Revision || old.Target.Service != c.Service {
			return out, access.ErrConflict
		}
		if c.Remove {
			expected := old.Target.DeployConfig
			expected.Remove = true
			if expected != c || s.Use == nil || s.Use(ctx, tx, a, old.Target.Machine) != nil {
				return out, access.ErrDenied
			}
			var busy bool
			if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM delivery_mutex WHERE physical=?)", domain.Physical(old.Target)).Scan(&busy); err != nil {
				return out, err
			}
			if busy {
				return out, access.ErrConflict
			}
			old.Target.Remove = true
			return targetChange{Actor: a, Destination: old, ProjectRevision: p.Revision}, nil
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
	rows, err := tx.QueryContext(ctx, `SELECT id FROM delivery_plans
 WHERE space_id=? AND expires_at>? AND json_extract(CAST(snapshot AS TEXT),'$.target.id')=?
 AND json_extract(CAST(snapshot AS TEXT),'$.target.revision')=? ORDER BY id`, a.Space, s.Bus.Now().UnixMilli(), c.ID, c.Revision)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return out, err
		}
		out.Plans = append(out.Plans, id)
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
		out = api.TargetImpact{Target: c.Destination.Target, User: c.Destination.Binding.User, Plans: len(c.Plans)}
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
		return s.saveTarget(ctx, tx, a, c.Destination)

	})
	if err != nil {
		return api.DeployTarget{}, err
	}
	return out, nil
}
func (s *Service) Targets(ctx context.Context, in api.ProjectRef) (api.TargetPage, error) {
	return s.TargetList(ctx, api.DeployTargetsQuery{ID: in.ID})
}

// VisibleTargets is shared with read-only projections in the same transaction.
// Executing against a target still requires VerifiedTarget.
func (s *Service) VisibleTargets(ctx context.Context, tx *sql.Tx, a access.Subject, project string) ([]api.DeployTarget, error) {
	if _, err := s.authorize(ctx, tx, a, project, "delivery.artifacts"); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT snapshot FROM delivery_targets p WHERE space_id=? AND project_id=? AND removed=0 AND revision=(SELECT MAX(revision) FROM delivery_targets WHERE space_id=p.space_id AND id=p.id) ORDER BY id`, a.Space, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.DeployTarget{}
	for rows.Next() {
		var raw []byte
		var v destination
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		t := v.Target
		if t.ProjectID == project && t.Machine.ProjectID == project && !t.Remove && s.Use != nil && s.Use(ctx, tx, a, t.Machine) == nil {
			out = append(out, t)
		}
	}
	return out, rows.Err()
}

func (s *Service) TargetList(ctx context.Context, in api.DeployTargetsQuery) (api.TargetPage, error) {
	out := api.TargetPage{Targets: []api.DeployTarget{}}
	err := s.LocalRead(ctx, "delivery.targets", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if len(in.Environment) > 128 {
			return access.ErrInvalid
		}
		var err error
		if out.Targets, err = s.VisibleTargets(ctx, tx, a, in.ID); err != nil {
			return err
		}
		sc := projects.Scope(in.ID)
		out.CanConfigure = s.Demand(ctx, tx, "delivery.targets", sc) == nil
		out.Services, err = projectServices(ctx, tx, a.Space, in.ID)
		if err != nil {
			return err
		}
		out.CanExecute = s.Demand(ctx, tx, "delivery.execute", sc) == nil
		out.CanDeploy = s.Demand(ctx, tx, "delivery.deploy", sc) == nil
		out.CanReconcile = s.Demand(ctx, tx, "delivery.reconcile", sc) == nil
		if in.Releases {
			out.Releases, err = s.serviceReleases(ctx, tx, a, in, out.Targets)
		}
		return err
	})
	if err != nil {
		return api.TargetPage{}, err
	}
	return out, nil
}

func (s *Service) saveTarget(ctx context.Context, tx *sql.Tx, a access.Subject, d destination) error {
	out := d.Target
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	if err = insertedRevision(tx.ExecContext(ctx, "INSERT INTO delivery_targets(space_id,project_id,id,revision,snapshot,removed) VALUES(?,?,?,?,?,?) ON CONFLICT(space_id,id,revision) DO NOTHING", a.Space, out.ProjectID, out.ID, out.Revision, raw, out.Remove)); err != nil {
		return err
	}
	event := "delivery.targets"
	if out.Remove {
		event = "delivery.target_detach"
	}
	return s.Audit(ctx, tx, a, event, out.ID+"."+strconv.FormatInt(out.Revision, 10))
}
