package app

import (
	"context"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type recreator interface {
	PlanRecreation(context.Context, string, string, string, string) (engine.RecreatePlan, api.ContainerRecreation, []domain.Mount, error)
	PlanRecovery(context.Context, engine.RecreatePlan) (string, error)
	Recreate(context.Context, *engine.RecreatePlan) error
	Recover(context.Context, engine.RecreatePlan) error
}

func recreation(kind string) bool { return kind == "recreate" || kind == "recover" }

func (o *operation) original(prior operation) error {
	old, host := prior.Host, o.Host
	if prior.Kind != "recreate" || prior.State != "success" || prior.Swap == nil || prior.Recreation == nil ||
		old.Engine != host.Engine || old.ProjectID != host.ProjectID || old.TargetID != host.TargetID ||
		old.Fingerprint != host.Fingerprint || old.Platform != host.Platform || old.Stage != host.Stage ||
		prior.Swap.Operation != prior.ID || prior.Swap.RuntimeUser != o.Binding.RuntimeUser {
		return access.ErrConflict
	}
	o.Swap, o.Recreation, o.Mounts = prior.Swap, prior.Recreation, prior.Mounts
	o.PackageID, o.Configuration, o.Image = prior.ID, prior.Configuration, prior.Swap.OriginalImage
	o.ContainerID, o.Name, o.Stop = prior.Swap.Candidate, prior.Name, true
	return nil
}

func (o *operation) previewRecreation(ctx context.Context, c Engine, id string) error {
	r, ok := c.(recreator)
	if !ok || o.Binding.ControlStamp == "" {
		return access.ErrDenied
	}
	if o.Kind == "recover" {
		key, err := r.PlanRecovery(ctx, *o.Swap)
		if err != nil {
			return err
		}
		o.Swap.Replacement = key
		return nil
	}
	plan, summary, volumes, err := r.PlanRecreation(ctx, o.ID, id, o.Image, o.Binding.RuntimeUser)
	if err != nil {
		return err
	}
	o.Swap, o.Recreation, o.Mounts = &plan, &summary, mounts(volumes)
	o.ContainerID, o.Name, o.Stop, o.Configuration = plan.Original, plan.Name, plan.Running, plan.Configuration
	o.BeforeState = "exited"
	if plan.Running {
		o.BeforeState = "running"
	}
	return nil
}

func (o *operation) runRecreation(ctx context.Context, c Engine) error {
	r, ok := c.(recreator)
	if !ok || o.Binding.ControlStamp == "" || o.Binding.Permission != "containers.image" || o.Swap == nil || o.Recreation == nil ||
		o.Name != o.Swap.Name || o.Configuration != o.Swap.Configuration || o.Binding.RuntimeUser != o.Swap.RuntimeUser {
		return access.ErrDenied
	}
	if o.Kind == "recover" {
		if o.PackageID != o.Swap.Operation || o.ContainerID != o.Swap.Candidate || o.Image != o.Swap.OriginalImage {
			return access.ErrConflict
		}
		if err := r.Recover(ctx, *o.Swap); err != nil {
			return err
		}
		o.Recreation.Restored = true
	} else {
		if o.ID != o.Swap.Operation || o.ContainerID != o.Swap.Original || o.Image != o.Swap.Image {
			return access.ErrConflict
		}
		err := r.Recreate(ctx, o.Swap)
		o.Recreation.Candidate = o.Swap.Candidate
		o.Recreation.Restored = errors.Is(err, engine.ErrRestored)
		if err != nil {
			return err
		}
	}
	o.AfterState = "created"
	if o.Swap.Running {
		o.AfterState = "running"
	} else if o.Kind == "recover" {
		o.AfterState = "exited"
	}
	return nil
}
