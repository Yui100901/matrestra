package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"io"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"golang.org/x/crypto/ssh"
)

type ArchiveDestination func(context.Context, *sql.Tx, access.Subject, string, string) (string, int64, error)
type ArchiveSend func(*ssh.Client, func() error, string, string, string, int64, io.Reader) error

func (s *Service) destination(ctx context.Context, tx *sql.Tx, b *binding, path string) error {
	if s.ArchiveDestination == nil || s.ArchiveSend == nil || b.Permission != "containers.archive" || path == "" {
		return access.ErrDenied
	}
	root, rev, err := s.ArchiveDestination(ctx, tx, b.Actor, b.Machine.Binding.NodeID, path)
	if err != nil || root == "" {
		return access.ErrDenied
	}
	b.ArchiveRoot, b.ArchiveRevision, b.ArchivePath = root, rev, path
	return nil
}

func (s *Service) canPublish(ctx context.Context, tx *sql.Tx, a access.Subject, t api.ContainerTarget) bool {
	if s.ArchiveDestination == nil || s.ArchiveSend == nil {
		return false
	}
	b, _, err := s.bind(ctx, tx, a, t, "containers.archive", api.GraphRef{}, false)
	return err == nil && s.destination(ctx, tx, &b, "image.tar") == nil
}

func (s *Service) previewArchive(ctx context.Context, in api.ContainerPreview) (api.ContainerOperation, error) {
	var out api.ContainerOperation
	if !object.MatchString(in.PackageID) || in.Image != "" || in.Tag != "" || in.Manifest != "" || in.ContainerID != "" || in.Create != nil ||
		!explanation(in.Reason) || len(in.Name) > 160 || strings.HasSuffix(in.Name, "/") {
		return out, access.ErrInvalid
	}
	err := s.Run(ctx, "containers.archive.plan", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		b, _, err := s.bind(ctx, tx, a, in.Target, "containers.archive", api.GraphRef{}, false)
		if err != nil {
			return err
		}
		source, sealed, err := readPackage(ctx, tx, b, in.PackageID, "export")
		if err != nil {
			return err
		}
		clear(sealed)
		id := rand.Text()
		path := "image-" + id + ".tar"
		if in.Name != "" {
			path = in.Name + "/" + path
		}
		if err = s.destination(ctx, tx, &b, path); err != nil {
			return err
		}
		o := newOperation(b, id, "archive", s.Bus.Now())
		o.Name, o.Reason, o.PackageID = path, in.Reason, source.ID
		o.Image, o.Manifest, o.Digest, o.Bytes = source.Image, source.Manifest, source.Digest, source.Bytes
		o.OriginEngine, o.OriginName, o.OriginHost = source.Host.Engine, source.Name, source.Host.Name
		if err = s.save(ctx, tx, a, &o); err != nil {
			return err
		}
		out = s.display(ctx, tx, a, o)
		return s.Audit(ctx, tx, a, "containers.archive.plan", o.ID)
	})
	return out, err
}

func (s *Service) publishArchive(ctx context.Context, d dispatch, guard Guard) error {
	b := d.op.Binding
	if d.lookup || b.Permission != "containers.archive" || d.op.Name != b.ArchivePath || s.ArchiveSend == nil {
		return access.ErrDenied
	}
	img, err := s.openImage(ctx, d.source, d.sealed)
	if err != nil {
		return err
	}
	defer img.Close()
	return s.Discover(ctx, b.Actor, b.Machine, guard, func(client *ssh.Client) error {
		r, w := io.Pipe()
		written := make(chan error, 1)
		go func() {
			err := img.WriteArchive(ctx, w, img.Pin(b.Host.Platform))
			_ = w.CloseWithError(err)
			written <- err
		}()
		recheck := func() error { return s.Bus.DB.Write(ctx, guard) }
		err := s.ArchiveSend(client, recheck, b.ArchiveRoot, b.ArchivePath, d.op.Digest, d.op.Bytes, r)
		_ = r.Close()
		return errors.Join(err, <-written)
	})
}
