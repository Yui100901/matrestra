package app

import (
	"compress/gzip"
	"context"
	"crypto/rand"
	"database/sql"
	"io"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (s *Service) UploadBundle(ctx context.Context, in api.ContainerTarget, src io.Reader) (api.ImageArchivePreview, error) {
	var empty api.ImageArchivePreview
	var b binding
	err := s.Run(ctx, "containers.bundle.inspect", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		b, _, err = s.bind(ctx, tx, a, in, "containers.image", api.GraphRef{}, false)
		return err
	})
	if err != nil {
		return empty, err
	}
	bundle, err := domain.StageArchiveBundle(ctx, src)
	if err != nil {
		return empty, access.ErrInvalid
	}
	defer bundle.Close()
	out := api.ImageArchivePreview{Bytes: bundle.Bytes, Digest: bundle.Digest, Gzip: bundle.Gzip}
	type saved struct {
		op     operation
		header []byte
	}
	var packages []saved
	committed := false
	defer func() {
		for _, v := range packages {
			clear(v.header)
			if !committed {
				s.discardImage(v.op)
			}
		}
	}()
	for _, entry := range bundle.Entries {
		pin := entry.Pin
		member := api.ImageArchiveMember{Image: pin.ID, Manifest: pin.Manifest, Platform: pin.Platform, Tags: []string{}}
		for _, tag := range entry.Tags {
			if engine.ValidImageTag(tag) {
				member.Tags = append(member.Tags, tag)
			}
		}
		// Foreign platforms remain visible in the preview but cannot become
		// import packages for a host with a different architecture.
		if pin.Platform == b.Host.Platform {
			o := newOperation(b, rand.Text(), "export", s.Bus.Now())
			o.Image, o.Manifest = pin.ID, pin.Manifest
			o.Reason = "离线归档校验通过，尚未写入 Docker"
			header, err := s.sealImage(ctx, &o, entry.Image, pin)
			if err != nil {
				return empty, err
			}
			packages = append(packages, saved{o, header})
			member.PackageID = o.ID
		}
		out.Items = append(out.Items, member)
	}
	err = s.Run(ctx, "containers.bundle.save", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if a != b.Actor {
			return access.ErrDenied
		}
		if _, err := s.recheck(ctx, tx, b); err != nil {
			return err
		}
		for _, v := range packages {
			o := v.op
			o.State, o.Outcome, o.FinishedAt = "success", "verified", s.Bus.Now().UnixMilli()
			if err := s.save(ctx, tx, a, &o); err != nil {
				return err
			}
			if err := storePackage(ctx, tx, o, v.header); err != nil {
				return err
			}
			if err := s.Audit(ctx, tx, a, "containers.archive.upload", o.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return empty, err
	}
	committed = true
	return out, nil
}

// A bundle can only combine individually exportable packages in the same
// project or on the same independent server. Reauthorize every source as
// one transaction after decrypting, before releasing any response bytes.
func (s *Service) DownloadBundle(ctx context.Context, in api.ImageArchiveSelection, write func() io.Writer) error {
	if len(in.Items) < 1 || len(in.Items) > domain.MaxArchiveEntries {
		return access.ErrInvalid
	}
	var entries []domain.ArchiveEntry
	var grants []binding
	seen := map[string]bool{}
	remaining := domain.BundleLimit
	for _, ref := range in.Items {
		if ref.ProjectID != in.Items[0].ProjectID || seen[ref.ID] || !object.MatchString(ref.ID) || ref.Revision <= 0 {
			return access.ErrInvalid
		}
		seen[ref.ID] = true
		b, o, sealed, err := s.archiveSource(ctx, ref)
		if err != nil {
			return err
		}
		if ref.ProjectID == "" && len(grants) > 0 && grants[0].Host.ContainerTarget != b.Host.ContainerTarget {
			clear(sealed)
			return access.ErrDenied
		}
		if o.Bytes <= 0 || o.Bytes > remaining {
			clear(sealed)
			return access.ErrInvalid
		}
		remaining -= o.Bytes
		img, err := s.openImage(ctx, o, sealed)
		clear(sealed)
		if err != nil {
			return err
		}
		defer img.Close()
		grants = append(grants, b)
		entries = append(entries, domain.ArchiveEntry{Image: img, Pin: img.Pin(o.Host.Platform)})
	}
	if domain.CheckArchiveBundle(ctx, entries) != nil {
		return access.ErrInvalid
	}
	err := s.Run(ctx, "containers.bundle.download", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		for i, b := range grants {
			if err := s.archiveGrant(ctx, tx, a, b, in.Items[i].ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	dst := write()
	if !in.Gzip {
		return domain.WriteArchiveBundle(ctx, dst, entries)
	}
	z := gzip.NewWriter(dst)
	if err := domain.WriteArchiveBundle(ctx, z, entries); err != nil {
		return err
	}
	return z.Close()
}
