package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	sshexec "github.com/Yui100901/matrestra/internal/platform/remote"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"golang.org/x/crypto/ssh"
)

// All facts that select a machine or source are frozen before preview.
// Only the public Deployment field ever crosses an HTTP boundary.
type deployment struct {
	api.Deployment
	Restored        bool `json:"restored,omitempty"`
	Graph           api.GraphRef
	Actor           access.Subject
	Machine         remote.Target
	Policy          domain.Host
	Pins            []variablePin
	Variables       variableStamp
	ProjectRevision int64
	Permission      string
}

func (s *Service) resolvePlan(ctx context.Context, tx *sql.Tx, a access.Subject, in api.DeployInput, point string, pins ...variablePin) (deployment, original, error) {
	var d deployment
	var v original
	p, err := s.authorize(ctx, tx, a, in.ProjectID, point)
	if err != nil {
		return d, v, err
	}
	if _, err = s.authorize(ctx, tx, a, in.ProjectID, "delivery.artifacts"); err != nil {
		return d, v, err
	}
	dst, err := loadDestination(ctx, tx, a.Space, in.TargetID)
	if err != nil {
		return d, v, err
	}
	if dst.Target.ProjectID != in.ProjectID || dst.Target.Revision != in.Revision {
		return d, v, access.ErrConflict
	}
	test := point == "delivery.deploy" && dst.Policy.Stage == "test"
	production := point == "delivery.execute" && dst.Policy.Stage == "production" && dst.Policy.Probe != ""
	if !test && !production {
		return d, v, access.ErrDenied
	}
	live, t, err := s.destination(ctx, tx, a, dst.Target.DeployConfig)
	if err != nil {
		return d, v, err
	}
	if live != dst {
		return d, v, access.ErrConflict
	}
	variables, err := s.environment(ctx, tx, a, dst.Target.Machine, pins...)
	if err != nil {
		return d, v, err
	}
	d.Variables, d.Pins = variables.stamp, pins
	v, err = s.readOriginal(ctx, tx, a.Space, api.ArtifactRef{ProjectID: in.ProjectID, ID: in.ArtifactID})
	if err != nil {
		return d, v, err
	}
	d.Actor, d.Machine, d.Policy, d.ProjectRevision, d.Permission = a, t, dst.Policy, p.Revision, point
	d.Target, d.Artifact, d.Member, d.Input = dst.Target, v.Meta, a.Member, in
	d.RunAs = t.Binding.User
	return d, v, nil
}
func (s *Service) validatePlan(ctx context.Context, tx *sql.Tx, d deployment) (original, error) {
	live, v, err := s.resolvePlan(ctx, tx, d.Actor, d.Input, d.Permission, d.Pins...)
	if err != nil {
		return original{}, err
	}
	if live.Target != d.Target || live.ProjectRevision != d.ProjectRevision || live.Machine != d.Machine || live.Policy != d.Policy || live.Variables != d.Variables || !reflect.DeepEqual(live.Artifact, d.Artifact) {
		return original{}, access.ErrConflict
	}
	return v, nil
}
func baseline(ctx context.Context, tx *sql.Tx, d deployment) error {
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT baseline FROM delivery_live WHERE physical=?", domain.Physical(d.Target)).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		if d.Before != (api.DeployBaseline{Platform: d.Artifact.Platform}) {
			return access.ErrConflict
		}
		return nil
	}
	if err != nil {
		return err
	}
	var b api.DeployBaseline
	if json.Unmarshal(raw, &b) != nil || b != d.Before || b.Platform != d.Artifact.Platform {
		return access.ErrConflict
	}
	return nil
}

type check func(context.Context, *sql.Tx) error

func (s *Service) exchange(ctx context.Context, d deployment, action string, v original, guard check) (runner.Receipt, error) {
	var reply runner.Receipt
	request := runner.Transfer{ID: d.ID, Action: action, Root: d.Policy.Root, Service: d.Target.Service, Probe: d.Policy.Probe, Before: d.Before, Expected: domain.Expected(d.ID, d.Artifact)}
	request.EnvironmentDigest, request.EnvironmentSize = d.Variables.Content, d.Variables.Size
	err := s.Connect(ctx, d.Actor, d.Machine, guard, func(client *ssh.Client) error {
		if action == "stage" {
			err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
				env, err := s.environment(ctx, tx, d.Actor, d.Target.Machine, d.Pins...)
				if err != nil {
					return err
				}
				if env.stamp != d.Variables {
					return access.ErrConflict
				}
				request.Variables = env.values
				return nil
			})
			if err != nil {
				return err
			}
			stream, err := v.open(ctx, s, d.Actor.Space)
			if err != nil {
				reply = runner.Receipt{State: "aborted", Reason: "source_corrupt", Actual: d.Before}
				return nil
			}
			defer stream.Close()
			request.Content = stream
		}
		session := sshexec.Session{Client: client, Recheck: func() error { return s.Bus.DB.Write(ctx, guard) }}
		var err error
		if s.Transfer != nil {
			reply, err = s.Transfer(session, request)
		} else {
			reply, err = runner.Deploy(session, request)
		}
		return err
	})
	return reply, err
}

func (s *Service) observeBaseline(ctx context.Context, d *deployment, t *contract.Task) error {
	now := s.Bus.Now()
	d.ID, d.CreatedAt, d.ExpiresAt = rand.Text(), now.UnixMilli(), now.Add(10*time.Minute).UnixMilli()
	reply, err := s.exchange(ctx, *d, "inspect", original{}, func(ctx context.Context, tx *sql.Tx) error {
		if t != nil {
			if err := s.Graph.GuardTask(ctx, tx, *t); err != nil {
				return err
			}
		}
		_, err := s.validatePlan(ctx, tx, *d)
		return err
	})
	if err != nil {
		return err
	}
	if reply.State != "observed" || reply.Actual.Platform != d.Artifact.Platform {
		return access.ErrConflict
	}
	d.Before = reply.Actual
	return nil
}

func (s *Service) PreviewDeploy(ctx context.Context, in api.DeployInput) (api.DeployPlan, error) {
	var d deployment
	err := s.Run(ctx, "delivery.preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		d, _, err = s.resolvePlan(ctx, tx, a, in, "delivery.deploy")
		if err != nil {
			return err
		}
		return gateAllows(ctx, tx, targetResource(d.Target), a.Space, in.ProjectID, d.Graph)
	})
	if err != nil {
		return api.DeployPlan{}, err
	}
	if err = s.observeBaseline(ctx, &d, nil); err != nil {
		return api.DeployPlan{}, err
	}
	err = s.Run(ctx, "delivery.preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if d.Actor != a {
			return access.ErrDenied
		}
		if _, err := s.validatePlan(ctx, tx, d); err != nil {
			return err
		}
		if err := baseline(ctx, tx, d); err != nil {
			return err
		}
		if err := free(ctx, tx, d); err != nil {
			return err
		}
		raw, err := json.Marshal(d)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM delivery_plans WHERE expires_at<=?", s.Bus.Now().UnixMilli()); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO delivery_plans(space_id,id,artifact_id,expires_at,snapshot) VALUES(?,?,?,?,?)", a.Space, d.ID, d.Artifact.ID, d.ExpiresAt, raw); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "delivery.preview", d.ID)
	})
	if err != nil {
		return api.DeployPlan{}, err
	}
	return d.DeployPlan, nil
}

func (s *Service) inspectDeploy(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.DeployRef) (deployment, error) {
	var d deployment
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT snapshot FROM delivery_plans WHERE space_id=? AND id=? AND expires_at>?", a.Space, ref.ID, s.Bus.Now().UnixMilli()).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return d, access.ErrConflict
	}
	if err != nil {
		return d, err
	}
	if json.Unmarshal(raw, &d) != nil || d.Actor != a || d.ID != ref.ID || d.Input.ProjectID != ref.ProjectID || d.Permission != "delivery.deploy" || d.Target.Stage != "test" {
		return deployment{}, access.ErrDenied
	}
	if _, err := s.validatePlan(ctx, tx, d); err != nil {
		return d, err
	}
	if err := baseline(ctx, tx, d); err != nil {
		return d, err
	}
	if err := gateAllows(ctx, tx, targetResource(d.Target), a.Space, ref.ProjectID, d.Graph); err != nil {
		return d, err
	}
	return d, free(ctx, tx, d)
}
func (s *Service) ReviewDeploy(ctx context.Context, in api.DeployReview) (api.Ticket, error) {
	return s.Acknowledge(ctx, "delivery.deploy", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.inspectDeploy(ctx, tx, a, in.Ref)
	})
}

func (s *Service) ApplyDeploy(ctx context.Context, in api.DeployApply) (api.Deployment, error) {
	var out api.Deployment
	err := s.Run(ctx, "delivery.deploy", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		d, err := s.inspectDeploy(ctx, tx, a, in.Ref)
		if err != nil {
			return err
		}
		if err = s.ConsumeImpact(ctx, tx, in.Token, "delivery.deploy", d); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM delivery_plans WHERE space_id=? AND id=?", a.Space, d.ID); err != nil {
			return err
		}
		d.JobID, err = s.Bus.Enqueue(ctx, tx, work.Trace{Space: a.Space, Actor: a.Principal, Subject: a.Member, Target: d.ID, Cause: d.ID}, work.Spec{Module: "delivery", Kind: "deploy", Recovery: work.Retry}, s.Bus.Now())
		if err != nil {
			return err
		}
		if err = s.reserve(ctx, tx, &d); err != nil {
			return err
		}
		out = d.Deployment
		return nil
	})
	if err != nil {
		return api.Deployment{}, err
	}
	return out, nil
}
