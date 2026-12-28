package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// A failed graph step alone says nothing about the remote effect. Only a
// verified abort or a confirmed activation with failed health is eligible.
// A successful activation changes the baseline even on a failed probe.
func retryableReceipt(old deployment, ref api.DeployRetryRef) bool {
	if old.RunID == "" || old.RunID != ref.RunID || old.JobID != ref.Operation || old.FinishedAt == 0 ||
		old.Status != "failed" || old.Healthy {
		return false
	}
	return old.Phase == "aborted" && old.After == old.Before && old.Reason != "source_corrupt" ||
		old.Phase == "confirmed" && old.Reason == "health_failed" && old.After == domain.Expected(old.ID, old.Artifact)
}

func (s *Service) retryEvidence(ctx context.Context, tx *sql.Tx, t contract.Task, d deployment) (api.Deployment, error) {
	if t.RetryOf == nil || t.Run.Source != "DEPLOY_RETRY" {
		return api.Deployment{}, access.ErrDenied
	}
	ref := *t.RetryOf
	old, err := loadDispatch(ctx, tx, t.Actor.Space, ref.Operation)
	if err != nil {
		return api.Deployment{}, err
	}
	if !retryableReceipt(old, ref) || old.Graph != d.Graph || old.Input != d.Input || old.Target != d.Target ||
		old.ProjectRevision != d.ProjectRevision || old.Machine != d.Machine || old.Policy != d.Policy || old.Permission != d.Permission ||
		old.Variables != d.Variables || !slices.Equal(old.Pins, d.Pins) || !reflect.DeepEqual(old.Artifact, d.Artifact) {
		return api.Deployment{}, access.ErrConflict
	}
	// Include later aborted attempts; checking the active slot alone would
	// miss them. A lookup for our own job must still be able to read it.
	var newer bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM delivery_deployments d
 WHERE d.space_id=? AND d.project_id=? AND d.rowid>(SELECT rowid FROM delivery_deployments WHERE space_id=? AND id=?)
 AND d.id<>? AND json_extract(CAST(d.snapshot AS TEXT),'$.input.targetId')=?)`,
		t.Actor.Space, d.Input.ProjectID, t.Actor.Space, old.ID, t.Job.ID, d.Input.TargetID).Scan(&newer)
	if err != nil {
		return api.Deployment{}, err
	}
	if newer {
		return api.Deployment{}, access.ErrConflict
	}
	return old.Deployment, nil
}

// RetryDeployment is a read-only check for the engine's confirmation.
// The worker obtains its own fresh permissions, artifact and remote baseline.
func (s *Service) RetryDeployment(ctx context.Context, tx *sql.Tx, t contract.Task, peers []string) (api.Deployment, error) {
	d, err := s.graphPlan(ctx, tx, t)
	if err != nil {
		return api.Deployment{}, err
	}
	old, err := s.retryEvidence(ctx, tx, t, d)
	if err != nil {
		return api.Deployment{}, err
	}
	d.Before = old.After
	if err = baseline(ctx, tx, d); err != nil {
		return api.Deployment{}, err
	}
	if err = free(ctx, tx, d); err != nil {
		return api.Deployment{}, err
	}
	if err = checkBatch(ctx, tx, t.Actor.Space, d, peers); err != nil {
		return api.Deployment{}, err
	}
	return old, nil
}

// Reading graph progress must not fetch artifact content or resolve secrets.
// This is only a hint. Preview, confirmation and dispatch use fresh checks.
func (s *Service) RetryCandidate(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.DeployRetryRef, peers []string) bool {
	d, err := loadDispatch(ctx, tx, a.Space, ref.Operation)
	if err != nil || !retryableReceipt(d, ref) || d.Permission != "delivery.deploy" && d.Permission != "delivery.execute" {
		return false
	}
	for _, point := range []string{"delivery.artifacts", d.Permission} {
		if _, err = s.authorize(ctx, tx, a, d.Input.ProjectID, point); err != nil {
			return false
		}
	}
	return checkBatch(ctx, tx, a.Space, d, peers) == nil
}

// Establish a real batch using only historical target records. Never
// contact another host or expose its configuration to the operator.
func checkBatch(ctx context.Context, tx *sql.Tx, space string, d deployment, peers []string) error {
	for _, ref := range peers {
		id, rev, ok := domain.Version(ref)
		if !ok {
			continue
		}
		var raw []byte
		err := tx.QueryRowContext(ctx, `SELECT snapshot FROM delivery_targets WHERE space_id=? AND project_id=? AND id=? AND revision=? AND removed=0`,
			space, d.Input.ProjectID, id, rev).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		var dst destination
		if json.Unmarshal(raw, &dst) != nil {
			return access.ErrConflict
		}
		v := dst.Target
		if v.ID == id && v.Revision == rev && v.ProjectID == d.Target.ProjectID && v.Service == d.Target.Service && v.Stage == d.Target.Stage &&
			v.Machine.Environment == d.Target.Machine.Environment && v.Machine.Target != d.Target.Machine.Target && v.Fingerprint != d.Target.Fingerprint {
			return nil
		}
	}
	return access.ErrConflict
}
