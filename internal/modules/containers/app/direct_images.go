package app

import (
	"context"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/modules/containers/registry"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type imageManager interface {
	PlanImage(context.Context, string, string, string) (engine.ImageMutation, error)
	ChangeImage(context.Context, engine.ImageMutation) error
}

func directImage(kind string) bool {
	switch kind {
	case "tag", "untag", "remove", "push", "pull", "export", "import", "deploy", "create":
		return true
	}
	return false
}

func validImageRequest(in api.ContainerPreview) bool {
	if in.Kind == "create" && (in.Create == nil || !engine.Launch(*in.Create).Valid()) {
		return false
	}
	if in.Kind == "deploy" || in.Kind == "create" {
		return domain.Name.MatchString(in.Name) && !domain.ContainerID.MatchString(in.Name) && domain.Digest(in.Image) && in.Tag == "" && in.ContainerID == "" && in.PackageID == "" && in.Manifest == ""
	}
	if in.Name != "" || in.ContainerID != "" {
		return false
	}
	switch in.Kind {
	case "import":
		return object.MatchString(in.PackageID) && in.Tag == "" && in.Manifest == "" && in.Image == ""
	case "pull":
		return registry.ValidTag(in.Tag) && domain.Digest(in.Manifest) && in.PackageID == "" && in.Image == ""
	}
	if !domain.Digest(in.Image) || in.Manifest != "" || in.PackageID != "" {
		return false
	}
	switch in.Kind {
	case "tag", "untag":
		return engine.ValidImageTag(in.Tag)
	case "push":
		return registry.ValidTag(in.Tag)
	case "remove", "export":
		return in.Tag == ""
	}
	return false
}

// The image ID, tag destination, source package and engine identity come
// from this preview. A decision can only refer to a saved operation.
func (s *Service) previewImage(ctx context.Context, c Engine, p Policy, o *operation) error {
	switch o.Kind {
	case "create":
		return s.launch(ctx, c, o, true, false)
	case "deploy":
		plan, ok := c.(interface {
			PreviewDeploy(context.Context, engine.Target) (engine.Receipt, error)
		})
		if !ok || o.Host.Stage != "test" {
			return access.ErrDenied
		}
		preview, err := plan.PreviewDeploy(ctx, o.target())
		if err != nil {
			return err
		}
		if preview.Image != o.Image || preview.Configuration == "" {
			return access.ErrConflict
		}
		o.Configuration = preview.Configuration
		return nil
	case "tag", "untag", "remove":
		manager, ok := c.(imageManager)
		if !ok {
			return access.ErrInvalid
		}
		plan, err := manager.PlanImage(ctx, o.Image, o.Kind, o.RegistryTag)
		if err != nil {
			return err
		}
		if plan.ID != o.Image || plan.Action != o.Kind || plan.Tag != o.RegistryTag || plan.Generation == "" {
			return access.ErrConflict
		}
		o.Mutation = plan
		o.Name = plan.Previous
		return nil
	case "import":
		return nil // readPackage already checked the source, project, stage and architecture.
	case "push", "export":
		inventory, err := c.Inventory(ctx)
		if err != nil {
			return err
		}
		found := false
		for _, item := range inventory.Images {
			if item.ID == o.Image {
				if found || (item.Platform != o.Host.Platform && !(o.Host.Platform == "linux/arm64" && item.Platform == "linux/arm64/v8")) {
					return access.ErrConflict
				}
				found = true
				if len(item.Tags) > 0 {
					o.Name = item.Tags[0]
				}
				o.Bytes = item.Size
			}
		}
		if !found {
			return access.ErrConflict
		}
		if o.Kind == "export" {
			return nil
		}
		if o.Host.RegistryVersion <= 0 {
			return access.ErrDenied
		}
	case "pull":
	default:
		return access.ErrInvalid
	}
	return s.private(ctx, o.Binding, p, s.guard(o.Binding), func(client *registry.Client, password []byte) error {
		old, err := client.ResolveOptional(ctx, password, o.RegistryTag)
		if err != nil {
			return err
		}
		if o.Kind == "pull" {
			if old != o.Manifest {
				return access.ErrConflict
			}
		} else {
			o.BeforeState = old
		}
		return nil
	})
}

func (s *Service) runImage(ctx context.Context, c Engine, o *operation, d dispatch, guard Guard) ([]byte, error) {
	if d.lookup || o.Binding.Permission != "containers.image" || o.Binding.Graph.ID != "" || o.RunID != "" {
		return nil, access.ErrDenied
	}
	switch o.Kind {
	case "create":
		return nil, s.launch(ctx, c, o, false, false)
	case "deploy":
		if o.Host.Stage != "test" || o.Image != o.Digest {
			return nil, access.ErrDenied
		}
	case "remove", "untag", "tag":
		manager, ok := c.(imageManager)
		if !ok || o.Mutation.ID != o.Image || o.Mutation.Tag != o.RegistryTag || o.Mutation.Action != o.Kind {
			return nil, access.ErrDenied
		}
		return nil, manager.ChangeImage(ctx, o.Mutation)
	case "push", "pull":
		if o.Host.Stage != "test" || !registry.ValidTag(o.RegistryTag) || (o.Kind == "push" && o.Host.RegistryVersion <= 0) {
			return nil, access.ErrDenied
		}
	case "import", "export":
	default:
		return nil, access.ErrDenied
	}
	// Share the same encrypted archive and pinned registry reader as graph steps.
	image := step{op: *o, source: d.source, policy: d.policy, data: d.sealed}
	ciphertext, err := s.executeImage(ctx, c, &image, guard)
	if err == nil {
		*o = image.op
	}
	return ciphertext, err
}
