package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

func explanation(s string) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= 500 && sanitize.Redact(s) == s
}

func newOperation(b binding, id, kind string, now time.Time) operation {
	return operation{Binding: b, ContainerOperation: api.ContainerOperation{
		ContainerRef: api.ContainerRef{ID: id, ProjectID: b.Host.ProjectID}, Host: b.Host, Kind: kind, Applicant: b.Actor.Member,
		State: "preview", CreatedAt: now.UnixMilli(), ExpiresAt: now.Add(30 * time.Minute).UnixMilli(),
		Mounts: []api.ContainerMount{}, Actions: []string{},
	}}
}

func (o operation) target() engine.Target {
	return engine.Target{Operation: o.ID, Name: o.Name, Digest: o.Digest, RuntimeUser: o.Binding.RuntimeUser}
}
func mounts(all []domain.Mount) []api.ContainerMount {
	result := []api.ContainerMount{}
	for _, v := range all {
		mode := "ro"
		if v.Writable {
			mode = "rw"
		}
		result = append(result, api.ContainerMount{Type: "volume", Name: v.Name, Destination: v.Destination, Access: mode})
	}
	return result
}
func control(kind string) bool {
	return kind == "start" || kind == "stop" || kind == "restart"
}

func validPreview(in api.ContainerPreview) bool {
	if !explanation(in.Reason) || (in.Create != nil) != (in.Kind == "create") {
		return false
	}
	if directImage(in.Kind) {
		return validImageRequest(in)
	}
	if in.Kind == "recreate" {
		return in.Manifest == "" && in.Tag == "" && domain.ContainerID.MatchString(in.ContainerID) && domain.Digest(in.Image) && in.PackageID == "" && in.Name == ""
	}
	if in.Image != "" || in.Manifest != "" || in.Tag != "" {
		return false
	}
	switch in.Kind {
	case "recover":
		return in.ContainerID == "" && object.MatchString(in.PackageID) && in.Name == ""
	case "rename", "remove_container":
		return in.Target.ProjectID == "" && strings.HasPrefix(in.Target.TargetID, serverPrefix) &&
			in.Location == nil && domain.ContainerID.MatchString(in.ContainerID) && in.PackageID == "" &&
			(in.Kind == "rename" && engine.StandaloneName(in.Name) || in.Kind == "remove_container" && in.Name == "")
	case "capture", "start", "stop", "restart":
		return domain.ContainerID.MatchString(in.ContainerID) && in.PackageID == "" && in.Name == ""
	case "restore":
		return in.ContainerID == "" && object.MatchString(in.PackageID) && domain.Name.MatchString(in.Name)
	default:
		return false
	}
}

func (s *Service) Preview(ctx context.Context, in api.ContainerPreview) (api.ContainerOperation, error) {
	if in.Location != nil && (!control(in.Kind) || in.Target.ProjectID == "") {
		return api.ContainerOperation{}, access.ErrInvalid
	}
	// A batch groups independent cleanups in the operator's history. Each
	// preview, proof, reservation and remote generation remains per object.
	if in.BatchID != "" && (in.Target.ProjectID != "" || !strings.HasPrefix(in.Target.TargetID, serverPrefix) ||
		in.Kind != "remove" && in.Kind != "remove_volume") {
		return api.ContainerOperation{}, access.ErrInvalid
	}
	if in.VolumeIdentity != "" && (in.Kind != "remove_volume" || !domain.Digest(in.VolumeIdentity)) ||
		in.Kind == "remove_volume" && in.BatchID != "" && in.VolumeIdentity == "" {
		return api.ContainerOperation{}, access.ErrInvalid
	}
	if retentionKind(in.Kind) || in.Kind == "remove_volume" {
		return s.previewRetention(ctx, in)
	}
	if in.Kind == "archive" {
		return s.previewArchive(ctx, in)
	}
	if !validPreview(in) {
		return api.ContainerOperation{}, access.ErrInvalid
	}
	if in.Target.ProjectID == "" && !control(in.Kind) && !standalone(in.Kind) && !recreation(in.Kind) && in.Kind != "remove" && in.Kind != "tag" && in.Kind != "untag" && in.Kind != "create" && in.Kind != "deploy" && in.Kind != "import" && in.Kind != "export" {
		return api.ContainerOperation{}, access.ErrDenied
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var o, src operation
	var p Policy
	var sealed []byte
	err := s.Run(ctx, "containers.preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var b binding
		var err error
		point := "containers." + in.Kind
		if control(in.Kind) {
			point = "containers.control"
		}
		if directImage(in.Kind) || recreation(in.Kind) || standalone(in.Kind) {
			point = "containers.image"
		}
		b, p, err = s.bind(ctx, tx, a, in.Target, point, api.GraphRef{}, in.Kind == "push" || in.Kind == "pull")
		if err != nil {
			return err
		}
		if in.Create != nil && in.Create.Start || recreation(in.Kind) || standalone(in.Kind) {
			if err = s.withControl(ctx, tx, &b); err != nil {
				return err
			}
		}
		o = newOperation(b, rand.Text(), in.Kind, s.Bus.Now())
		if in.Location != nil {
			ref := *in.Location
			o.Location, o.Name = &ref, ref.Name
			if err = s.checkLocation(ctx, tx, o); err != nil {
				return err
			}
		}
		if err := o.bindCleanupBatch(in.BatchID); err != nil {
			return err
		}
		o.Reason = in.Reason
		o.Image, o.RegistryTag, o.Manifest = in.Image, in.Tag, in.Manifest
		if in.Kind == "deploy" || in.Kind == "create" {
			if b.Host.Stage != "test" {
				return access.ErrDenied
			}
			o.Name, o.Digest = in.Name, in.Image
			if in.Create != nil {
				if err = s.prepareLaunch(&o, *in.Create); err != nil {
					return err
				}
			}
		}
		if in.Kind == "recover" {
			prior, err := load(ctx, tx, a.Space, in.PackageID)
			if err != nil {
				return err
			}
			if err = o.original(prior); err != nil {
				return err
			}
		}
		if in.Kind == "import" {
			src, sealed, err = readPackage(ctx, tx, b, in.PackageID, "export")
			if err != nil {
				return err
			}
			o.Image, o.Manifest, o.Digest, o.Bytes, o.PackageID = src.Image, src.Manifest, src.Digest, src.Bytes, src.ID
			o.OriginHost, o.OriginEngine, o.OriginName = src.Host.Name, src.Host.Engine, src.Name
		}
		if in.Kind == "restore" {
			src, sealed, err = readPackage(ctx, tx, b, in.PackageID, "capture")
			if err != nil {
				return err
			}
			o.Name, o.PackageID, o.Digest, o.Bytes = in.Name, src.ID, src.Digest, src.Bytes
			o.Manifest = src.Manifest
			o.OriginHost, o.OriginEngine, o.OriginName = src.Host.Name, src.Host.Engine, src.Name
		}
		return s.Audit(ctx, tx, a, "containers.plan", o.ID)
	})
	if err != nil {
		return api.ContainerOperation{}, err
	}
	defer clear(sealed)
	var data []byte
	if in.Kind == "restore" {
		data, err = s.open(src, sealed)
		if err != nil {
			return api.ContainerOperation{}, err
		}
		defer clear(data)
	}
	b := o.Binding
	guard := s.guard(b)
	bound := o
	err = s.Connect(ctx, b.Actor, b.Machine, p, func(ctx context.Context, tx *sql.Tx) error {
		if err := guard(ctx, tx); err != nil {
			return err
		}
		return s.checkLocation(ctx, tx, bound)
	}, func(c Engine) error {
		if directImage(in.Kind) {
			return s.previewImage(ctx, c, p, &o)
		}
		if recreation(in.Kind) {
			return o.previewRecreation(ctx, c, in.ContainerID)
		}
		if standalone(in.Kind) {
			return o.previewStandalone(ctx, c, in.ContainerID, in.Name)
		}
		if control(in.Kind) {
			controller, ok := c.(Controller)
			if !ok {
				return access.ErrInvalid
			}
			plan, err := controller.PlanControl(ctx, in.ContainerID, in.Kind)
			if err != nil {
				return err
			}
			if plan.ID != in.ContainerID || plan.Generation == "" || o.Location != nil && plan.Name != o.Location.Name {
				return access.ErrConflict
			}
			o.Process = plan
			o.ContainerID, o.Name, o.Image = plan.ID, plan.Name, plan.Image
			o.BeforeState, o.Stop = plan.Status, in.Kind != "start"
		} else if in.Kind == "capture" {
			plan, err := c.Preview(ctx, in.ContainerID)
			if err != nil {
				return err
			}
			o.Source = plan
			o.ContainerID, o.Name, o.Image = plan.ID, plan.Name, plan.Image
			o.Configuration, o.Stop, o.Mounts = plan.Configuration, plan.Running, mounts(plan.Mounts)
		} else {
			result, err := c.PreviewRestore(ctx, o.target(), data)
			if err != nil {
				return err
			}
			o.Image, o.Configuration, o.Mounts = result.Image, result.Configuration, mounts(result.Mounts)
			if len(o.Mounts) != len(src.Mounts) || o.Image != src.Image || o.Configuration != src.Configuration {
				return access.ErrConflict
			}
			for i, m := range src.Mounts {
				if m.Destination != o.Mounts[i].Destination || m.Access != o.Mounts[i].Access {
					return access.ErrConflict
				}
				o.Mounts[i].SourceName = m.Name
			}
		}
		return nil
	})
	if err != nil {
		return api.ContainerOperation{}, access.ErrConflict
	}
	var out api.ContainerOperation
	err = s.Run(ctx, "containers.preview_result", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if a != b.Actor {
			return access.ErrDenied
		}
		if _, err := s.recheck(ctx, tx, b); err != nil {
			return err
		}
		if err := s.checkStandalone(ctx, tx, o); err != nil {
			return err
		}
		if err := s.checkLocation(ctx, tx, o); err != nil {
			return err
		}
		if err := protection(ctx, tx, &o, true); err != nil {
			return err
		}
		if err := s.save(ctx, tx, a, &o); err != nil {
			return err
		}
		out = s.display(ctx, tx, a, o)
		return nil
	})
	if err != nil {
		return api.ContainerOperation{}, err
	}
	return out, nil
}
