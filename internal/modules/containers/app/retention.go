package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func retentionKind(kind string) bool {
	switch kind {
	case "protect_image", "unprotect_image", "protect_volume", "unprotect_volume":
		return true
	}
	return false
}

// The client supplies a UUID for one selection, never an existing server-side
// batch identifier. A different operator or space gets a different history.
func (o *operation) bindCleanupBatch(request string) error {
	if request == "" {
		return nil
	}
	id, err := access.CreationID(o.Binding.Actor, "containers.cleanup", request)
	if err != nil {
		return err
	}
	o.BatchID = id
	return nil
}

func retentionKey(o operation) string {
	if strings.HasSuffix(o.Kind, "_volume") {
		return "volume:" + o.Name
	}
	return "image:" + o.Image
}

func protection(ctx context.Context, tx *sql.Tx, o *operation, preview bool) error {
	if !retentionKind(o.Kind) && o.Kind != "remove" && o.Kind != "remove_volume" {
		return nil
	}
	var revision int64
	var protected bool
	err := tx.QueryRowContext(ctx, "SELECT revision,protected FROM containers_retention WHERE space_id=? AND engine=? AND resource=?", o.Binding.Actor.Space, o.Host.Engine, retentionKey(*o)).Scan(&revision, &protected)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if protected != strings.HasPrefix(o.Kind, "unprotect_") {
		return access.ErrConflict
	}
	if o.Kind == "remove" || o.Kind == "remove_volume" {
		refs, err := engineReferences(ctx, tx, o.Binding.Actor.Space, o.Host.Engine)
		if err != nil {
			return err
		}
		if len(refs[retentionKey(*o)]) != 0 {
			return access.ErrConflict
		}
	}
	if preview {
		o.RetentionRevision = revision
	} else if revision != o.RetentionRevision {
		return access.ErrConflict
	}
	return nil
}

func saveProtection(ctx context.Context, tx *sql.Tx, o operation) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO containers_retention(space_id,engine,resource,revision,protected)
 VALUES(?,?,?,1,?) ON CONFLICT(space_id,engine,resource) DO UPDATE SET revision=revision+1,protected=excluded.protected`,
		o.Binding.Actor.Space, o.Host.Engine, retentionKey(o), strings.HasPrefix(o.Kind, "protect_"))
	return err
}
func loadRetention(ctx context.Context, tx *sql.Tx, space string, out *api.ContainerInventory) error {
	rows, err := tx.QueryContext(ctx, "SELECT resource FROM containers_retention WHERE space_id=? AND engine=? AND protected=1", space, out.Host.Engine)
	if err != nil {
		return err
	}
	defer rows.Close()
	keys := map[string]bool{}
	for rows.Next() {
		var k string
		if err = rows.Scan(&k); err != nil {
			return err
		}
		keys[k] = true
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	refs, err := engineReferences(ctx, tx, space, out.Host.Engine)
	if err != nil {
		return err
	}
	for i, v := range out.Images {
		out.Images[i].Protected = keys["image:"+v.ID]
		out.Images[i].References = refs["image:"+v.ID]
	}
	for i, v := range out.Volumes {
		out.Volumes[i].Protected = keys["volume:"+v.Name]
		out.Volumes[i].References = refs["volume:"+v.Name]
	}
	return nil
}

type volumeCleaner interface {
	PlanVolume(context.Context, string) (string, error)
	RemoveVolume(context.Context, string, string) error
}

func (s *Service) previewRetention(ctx context.Context, in api.ContainerPreview) (api.ContainerOperation, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	var out api.ContainerOperation
	volume := strings.HasSuffix(in.Kind, "_volume")
	if !explanation(in.Reason) || in.Create != nil || in.Tag != "" || in.PackageID != "" || in.ContainerID != "" || in.Manifest != "" ||
		volume && (in.Image != "" || !domain.Name.MatchString(in.Name)) || !volume && (in.Name != "" || !domain.Digest(in.Image)) {
		return out, access.ErrInvalid
	}
	var o operation
	err := s.observe(ctx, in.Target, "containers.image", false, func(b binding, p Policy, guard Guard) error {
		o = newOperation(b, rand.Text(), in.Kind, s.Bus.Now())
		if err := o.bindCleanupBatch(in.BatchID); err != nil {
			return err
		}
		o.Name, o.Image, o.Reason = in.Name, in.Image, in.Reason
		if in.Kind == "remove_volume" {
			if err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error { return s.withControl(ctx, tx, &o.Binding) }); err != nil {
				return err
			}
			guard = s.guard(o.Binding)
		}
		return s.Connect(ctx, b.Actor, b.Machine, p, guard, func(c Engine) error {
			if in.Kind == "remove_volume" {
				cleaner, ok := c.(volumeCleaner)
				if !ok {
					return access.ErrDenied
				}
				var err error
				o.Configuration, err = cleaner.PlanVolume(ctx, o.Name)
				if err == nil && in.VolumeIdentity != "" && in.VolumeIdentity != o.Configuration {
					return access.ErrConflict
				}
				return err
			}
			v, err := c.Inventory(ctx)
			if err != nil {
				return err
			}
			if volume && !slices.ContainsFunc(v.Volumes, func(x engine.VolumeItem) bool { return x.Name == in.Name }) ||
				!volume && !slices.ContainsFunc(v.Images, func(x engine.ImageItem) bool { return x.ID == in.Image }) {
				return access.ErrConflict
			}
			return nil
		})
	})
	if err != nil {
		return out, err
	}
	err = s.Run(ctx, "containers.retention", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if o.Binding.Actor != a {
			return access.ErrDenied
		}
		if _, err := s.recheck(ctx, tx, o.Binding); err != nil {
			return err
		}
		if err := protection(ctx, tx, &o, true); err != nil {
			return err
		}
		if err := s.save(ctx, tx, a, &o); err != nil {
			return err
		}
		out = s.display(ctx, tx, a, o)
		return s.Audit(ctx, tx, a, "containers.retention", o.ID)
	})
	return out, err
}
