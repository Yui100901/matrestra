package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/modules/containers/registry"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type step struct {
	op, source operation
	policy     Policy
	artifact   api.Artifact
	input      engine.Executable
	directory  domain.BuildDirectory
	buildArgs  map[string]string
	data       []byte
}

func (s *Service) planStep(ctx context.Context, tx *sql.Tx, t contract.Task, kind string) (step, error) {
	var d step
	args := map[string]string{}
	for _, input := range t.Inputs {
		args[input.Name] = input.Value
	}
	ref, ok := domain.Location(args["project"], args["target"])
	if !ok || t.Run.GraphID == "" || t.Run.Version < 1 {
		return d, access.ErrDenied
	}
	g := api.GraphRef{ID: t.Run.GraphID, Version: t.Run.Version}
	b, p, err := s.bindGraph(ctx, tx, t.Actor, ref, "containers.image", g, kind == "pull" || kind == "push", kind == "compose")
	if err != nil {
		return d, err
	}
	if (b.Host.Stage != "test" && kind != "compose") || b.Host.Platform != args["platform"] {
		return d, access.ErrDenied
	}
	d.policy = p
	o := newOperation(b, t.Job.ID, kind, s.Bus.Now())
	o.Job, o.RunID, o.State = t.Job.ID, t.Run.ID, "running"
	switch kind {
	case "compose":
		if err = s.prepareCompose(ctx, tx, t, &o, args); err != nil {
			return d, err
		}
	case "record":
		o.Name, _, _ = strings.Cut(args["product"], "@")
		o.Image, o.Manifest = args["image"], args["manifest"]
		r, e := s.imageProduct(ctx, tx, t, o, args)
		if e != nil {
			return d, e
		}
		o.Registration = &r
	case "dockerfile":
		return s.planDockerfile(ctx, tx, t, o, p, args)
	case "build":
		id := args["artifact"]
		o.ArtifactID = id
		if s.Graph.GuardArtifact(ctx, tx, t, id) != nil {
			return d, access.ErrDenied
		}
		d.artifact, d.input.Write, err = s.Delivery.VerifiedExecutable(ctx, tx, t.Actor, api.ArtifactRef{ID: id, ProjectID: ref.ProjectID})
		if err != nil || d.artifact.Platform != b.Host.Platform || t.Run.Source == "UPSTREAM" && d.artifact.RunID != t.Run.Parent {
			return d, access.ErrDenied
		}
		d.input.Size = d.artifact.Bytes
		o.Digest = "sha256:" + d.artifact.Digest
	case "push", "export", "deploy":
		o.Image = args["image"]
		if !domain.Digest(o.Image) {
			return d, access.ErrDenied
		}
		if kind == "push" {
			o.RegistryTag = args["tag"]
			if b.Host.RegistryVersion <= 0 || !registry.ValidTag(o.RegistryTag) {
				return d, access.ErrDenied
			}
		}
		if kind == "deploy" {
			o.Name, o.Digest = args["name"], o.Image
			if !domain.Name.MatchString(o.Name) || domain.ContainerID.MatchString(o.Name) {
				return d, access.ErrDenied
			}
		}
	case "pull":
		o.Manifest = args["manifest"]
		if !domain.Digest(o.Manifest) {
			return d, access.ErrDenied
		}
	case "import":
		o.PackageID = args["package"]
		d.source, d.data, err = readPackage(ctx, tx, b, o.PackageID, "export")
		if err != nil {
			return d, err
		}
		o.Digest, o.Bytes, o.Manifest = d.source.Digest, d.source.Bytes, d.source.Manifest
	default:
		return d, access.ErrDenied
	}
	d.op = o
	return d, nil
}

func (s *Service) AuthorizeStep(ctx context.Context, tx *sql.Tx, t contract.Task, kind string) error {
	d, err := s.planStep(ctx, tx, t, kind)
	clear(d.data)
	if kind == "compose" && errors.Is(err, access.ErrInvalid) {
		return access.ErrDenied
	}
	return err
}

// GuardTask fences the actual graph attempt, including the graph revision,
// lease generation, upstream rule and input digest. A handler cannot be
// invoked independently with a recycled task or a different image.
func (s *Service) stepGuard(t contract.Task, o operation) Guard {
	return func(ctx context.Context, tx *sql.Tx) error {
		if err := s.Graph.GuardTask(ctx, tx, t); err != nil {
			return err
		}
		live, err := load(ctx, tx, t.Actor.Space, o.ID)
		if err != nil || live.Revision != o.Revision || live.State != "running" || live.Job != t.Job.ID {
			return work.ErrLease
		}
		if err = owns(ctx, tx, live); err != nil {
			return err
		}
		if _, err = s.authorized(ctx, tx, live); err != nil {
			return err
		}
		if o.Kind == "record" {
			return s.guardImageProduct(ctx, tx, t, live)
		}
		if o.Kind == "compose" {
			return s.guardCompose(ctx, tx, t, live)
		}
		if o.Kind == "build" {
			for _, in := range t.Inputs {
				if in.Name == "artifact" {
					return s.Graph.GuardArtifact(ctx, tx, t, in.Value)
				}
			}
			return access.ErrDenied
		}
		return nil
	}
}

func (s *Service) executeImage(ctx context.Context, c Engine, d *step, guard Guard) ([]byte, error) {
	o := &d.op
	b, p := o.Binding, d.policy
	platform := o.Host.Platform
	var err error
	switch o.Kind {
	case "record":
		return nil, inspectRegistration(ctx, c, o)
	case "compose":
		return nil, s.dispatchCompose(ctx, c, o, false)
	case "build":
		o.Image, err = c.Build(ctx, d.input, o.Digest, platform)
	case "deploy":
		result, e := c.Deploy(ctx, o.target(), false)
		if e != nil {
			return nil, e
		}
		if result.Image != o.Image || result.Health != "healthy" || !domain.ContainerID.MatchString(result.Container) {
			return nil, access.ErrConflict
		}
		o.ContainerID, o.Health, o.Configuration = result.Container, result.Health, result.Configuration
	case "export", "push":
		image, e := c.Export(ctx, o.Image)
		if e != nil {
			return nil, e
		}
		defer image.Close()
		pin := image.Pin(platform)
		if o.Image != pin.ID && o.Image != pin.Manifest {
			return nil, access.ErrConflict
		}
		o.Manifest = pin.Manifest
		if o.Kind == "push" {
			err = s.private(ctx, b, p, guard, func(r *registry.Client, secret []byte) error {
				if b.Graph.ID == "" {
					current, err := r.ResolveOptional(ctx, secret, o.RegistryTag)
					if err != nil || current != o.BeforeState {
						return engine.ErrImageChanged
					}
					return r.PushChecked(ctx, secret, o.RegistryTag, image, pin, o.BeforeState)
				}
				return r.Push(ctx, secret, o.RegistryTag, image, pin)
			})
		} else {
			return s.sealImage(ctx, o, image, pin)
		}
	case "import", "pull":
		var image domain.Image
		if o.Kind == "import" {
			image, err = s.openImage(ctx, d.source, d.data)
		} else {
			err = s.private(ctx, b, p, guard, func(r *registry.Client, secret []byte) error {
				if b.Graph.ID == "" {
					current, err := r.Resolve(ctx, secret, o.RegistryTag)
					if err != nil || current != o.Manifest {
						return engine.ErrImageChanged
					}
				}
				var e error
				image, e = r.Pull(ctx, secret, o.Manifest, platform)
				return e
			})
		}
		if err != nil {
			return nil, err
		}
		defer image.Close()
		pin := image.Pin(platform)
		if pin.Manifest != o.Manifest {
			return nil, access.ErrConflict
		}
		if err = c.Import(ctx, image, pin); err == nil {
			o.Image, err = c.LocalID(ctx, pin)
		}
	default:
		return nil, access.ErrDenied
	}
	return nil, err
}

func (s *Service) RunStep(ctx context.Context, t contract.Task, kind string) (api.ContainerOperation, error) {
	var d step
	err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if err := s.Graph.GuardTask(ctx, tx, t); err != nil {
			return err
		}
		var err error
		d, err = s.planStep(ctx, tx, t, kind)
		if err != nil {
			return err
		}
		if err = reserve(ctx, tx, d.op); err != nil {
			return err
		}
		return s.save(ctx, tx, t.Actor, &d.op)
	})
	defer clear(d.data)
	if err != nil {
		return api.ContainerOperation{State: "failed"}, nil
	}
	if kind == "dockerfile" {
		return s.runDockerfile(ctx, t, d)
	}
	guard := s.stepGuard(t, d.op)
	var ciphertext []byte
	var effectErr error
	invoked := false
	callErr := s.Connect(ctx, t.Actor, d.op.Binding.Machine, d.policy, guard, func(c Engine) error {
		invoked = true
		ciphertext, effectErr = s.executeImage(ctx, c, &d, guard)
		return effectErr
	})
	err = s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if err := s.Bus.CheckLease(ctx, tx, t.Job); err != nil {
			return err
		}
		check := guard(ctx, tx)
		// A lost transport acknowledgement after a successful remote switch
		// is ambiguous. A verified refusal or rollback is terminal.
		if kind == "compose" && callErr != nil && check == nil && (!invoked || effectErr != nil) &&
			!errors.Is(callErr, engine.ErrComposeUncertain) && !errors.Is(effectErr, engine.ErrComposeUncertain) {
			if errors.Is(effectErr, engine.ErrRestored) && len(d.op.ComposeInstances) > 0 {
				return s.finish(ctx, tx, t.Actor, &d.op, "failed", "restored_original", nil)
			}
			return s.finish(ctx, tx, t.Actor, &d.op, "failed", "compose_refused", nil)
		}
		if callErr != nil || check != nil {
			live, err := load(ctx, tx, t.Actor.Space, d.op.ID)
			if err != nil {
				return err
			}
			d.op = live
			if kind == "record" {
				return s.finish(ctx, tx, t.Actor, &d.op, "failed", "image_not_recorded", nil)
			}
			if kind == "export" {
				return s.finish(ctx, tx, t.Actor, &d.op, "failed", "export_failed", nil)
			}
			return s.finish(ctx, tx, t.Actor, &d.op, "review", "lost_receipt", nil)
		}
		return s.finish(ctx, tx, t.Actor, &d.op, "success", "verified", ciphertext)
	})
	if kind == "export" && ciphertext != nil && (err != nil || d.op.State != "success") {
		s.discardImage(d.op)
	}
	return d.op.ContainerOperation, err
}

// Lost graph receipts may query durable results, never reissue a push,
// import, build or deployment. Operators inspect ambiguous effects separately.
func (s *Service) LookupStep(ctx context.Context, t contract.Task, kind string) (api.ContainerOperation, error) {
	var result api.ContainerOperation
	err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if err := s.Bus.CheckLease(ctx, tx, t.Job); err != nil {
			return err
		}
		o, err := load(ctx, tx, t.Actor.Space, t.Job.ID)
		if errors.Is(err, access.ErrConflict) {
			result.State = "failed"
			return nil
		}
		if err != nil {
			return err
		}
		if o.Kind != kind || o.Binding.Actor != t.Actor || o.RunID != t.Run.ID {
			return access.ErrDenied
		}
		if o.State == "running" && kind == "record" {
			if err = s.finish(ctx, tx, t.Actor, &o, "failed", "image_not_recorded", nil); err != nil {
				return err
			}
		}
		if o.State == "running" {
			if err = s.finish(ctx, tx, t.Actor, &o, "review", "lost_receipt", nil); err != nil {
				return err
			}
		}
		result = o.ContainerOperation
		return nil
	})
	return result, err
}
