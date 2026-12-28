package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Reusing an old artifact alone is not a rollback. Follow exactly the two
// preceding on-target slots. Referencing a different incarnation of the
// service or returning to a same-digest copy is not proof of restoration.
func verifyPreviousRelease(ctx context.Context, tx *sql.Tx, current deployment) error {
	if current.Before.Slot == "" || current.Before.Digest == current.After.Digest || current.Status != "success" {
		return access.ErrDenied
	}
	previous, err := loadDispatch(ctx, tx, current.Actor.Space, current.Before.Slot)
	if err != nil {
		return err
	}
	if previous.Before.Slot == "" || previous.Before.Digest != current.After.Digest {
		return access.ErrDenied
	}
	original, err := loadDispatch(ctx, tx, current.Actor.Space, previous.Before.Slot)
	if err != nil {
		return err
	}
	if !restoredRelease(original, previous, current) {
		return access.ErrDenied
	}
	return nil
}

func restoredRelease(original, previous, current deployment) bool {
	target := current.Target
	if current.Actor.Space == "" || target.ID == "" || target.ProjectID == "" || target.Service == "" || target.Path == "" ||
		target.Fingerprint == "" || target.Revision < 1 || target.Machine.Target == "" || target.Machine.ProjectID != target.ProjectID {
		return false
	}
	for _, v := range []*deployment{&original, &previous, &current} {
		if v.ID == "" || v.Status != "success" || !v.Healthy || v.Phase != "confirmed" || v.Reason != "" ||
			v.CreatedAt <= 0 || v.FinishedAt < v.CreatedAt || v.Actor.Space != current.Actor.Space ||
			v.Target != target || v.Machine != current.Machine || v.Policy != current.Policy ||
			v.Input.ProjectID != target.ProjectID || v.Input.TargetID != target.ID || v.Input.Revision != target.Revision ||
			v.Input.ArtifactID == "" || v.Input.ArtifactID != v.Artifact.ID || v.Artifact.ProjectID != target.ProjectID ||
			v.Artifact.Digest == "" || v.After != domain.Expected(v.ID, v.Artifact) {
			return false
		}
	}
	return original.ID != previous.ID && previous.ID != current.ID && original.ID != current.ID &&
		original.FinishedAt <= previous.CreatedAt && previous.FinishedAt <= current.CreatedAt &&
		previous.Before == original.After && current.Before == previous.After &&
		original.Artifact.ID == current.Artifact.ID && original.Artifact.ID != previous.Artifact.ID &&
		current.After.Digest != previous.After.Digest && domain.Expected(original.ID, current.Artifact) == original.After
}
