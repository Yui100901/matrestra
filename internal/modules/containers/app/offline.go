package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"io"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// UploadArchive stages only an image package. The separate import operation
// retains the ordinary target confirmation and worker lease.
func (s *Service) UploadArchive(ctx context.Context, in api.ContainerTarget, src io.Reader) (api.ContainerOperation, error) {
	var b binding
	err := s.Run(ctx, "containers.upload", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		b, _, err = s.bind(ctx, tx, a, in, "containers.image", api.GraphRef{}, false)
		return err
	})
	if err != nil {
		return api.ContainerOperation{}, err
	}
	img, err := domain.StageUpload(ctx, src, b.Host.Platform)
	if err != nil {
		return api.ContainerOperation{}, access.ErrInvalid
	}
	defer img.Close()
	pin := img.Pin(b.Host.Platform)
	o := newOperation(b, rand.Text(), "export", s.Bus.Now())
	o.Image, o.Manifest = pin.ID, pin.Manifest
	o.Reason = "从本机上传离线镜像，尚未写入 Docker"
	sealed, err := s.sealImage(ctx, &o, img, pin)
	if err != nil {
		return api.ContainerOperation{}, err
	}
	defer clear(sealed)
	err = s.Run(ctx, "containers.upload.save", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if a != b.Actor {
			return access.ErrDenied
		}
		if _, err := s.recheck(ctx, tx, b); err != nil {
			return err
		}
		o.FinishedAt = s.Bus.Now().UnixMilli()
		o.State, o.Outcome = "success", "verified"
		if err := s.save(ctx, tx, a, &o); err != nil {
			return err
		}
		if err := storePackage(ctx, tx, o, sealed); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "containers.archive.upload", o.ID)
	})
	if err != nil {
		s.discardImage(o)
		return api.ContainerOperation{}, err
	}
	return o.ContainerOperation, nil
}

// Verify the entire sealed package before emitting any bytes. A separate
// capability is required to take a copy out of the project.
func (s *Service) DownloadArchive(ctx context.Context, in api.ContainerRef, write func(int64) io.Writer) error {
	b, o, sealed, err := s.archiveSource(ctx, in)
	if err != nil {
		return err
	}
	defer clear(sealed)
	img, err := s.openImage(ctx, o, sealed)
	if err != nil {
		return err
	}
	defer img.Close()
	err = s.Run(ctx, "containers.download.verify", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		return s.archiveGrant(ctx, tx, a, b, o.ID)
	})
	if err != nil {
		return err
	}
	return img.WriteArchive(ctx, write(o.Bytes), img.Pin(o.Host.Platform))
}

func (s *Service) archiveSource(ctx context.Context, in api.ContainerRef) (binding, operation, []byte, error) {
	var b binding
	var o operation
	var sealed []byte
	err := s.Run(ctx, "containers.download", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		v, err := load(ctx, tx, a.Space, in.ID)
		if err != nil || v.ProjectID != in.ProjectID || v.Revision != in.Revision {
			return access.ErrDenied
		}
		b, _, err = s.bind(ctx, tx, a, v.Host.ContainerTarget, "containers.archive", api.GraphRef{}, false)
		if err != nil || b.Host.Engine != v.Host.Engine || b.Host.Fingerprint != v.Host.Fingerprint {
			return access.ErrDenied
		}
		o, sealed, err = readPackage(ctx, tx, b, v.ID, "export")
		return err
	})
	return b, o, sealed, err
}

func (s *Service) archiveGrant(ctx context.Context, tx *sql.Tx, a access.Subject, b binding, id string) error {
	if a != b.Actor {
		return access.ErrDenied
	}
	if _, err := s.recheck(ctx, tx, b); err != nil {
		return err
	}
	return s.Audit(ctx, tx, a, "containers.archive.download", id)
}
