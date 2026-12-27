package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"regexp"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const imageDirectory = "containers-v1"

func imageFile(space, project, id string) string {
	fields, _ := json.Marshal([]string{space, project, id})
	digest := sha256.Sum256(fields)
	return hex.EncodeToString(digest[:]) + ".mxc"
}

// Separate the per-block domain from legacy, monolithic sealed packages.
// The final length and digest become known only after the canonical tar is
// closed. The encrypted SQL header authenticates both before any read.
func imageScope(o operation) []byte {
	o.Digest = ""
	return append(append(contextData(o), 0), []byte("image/v1/"+o.Manifest)...)
}
func imageHeader(o operation) []byte {
	data, _ := json.Marshal([]any{"image/v1", o.Manifest, o.Bytes})
	return data
}

func (s *Service) sealImage(ctx context.Context, o *operation, img domain.Image, p domain.Pin) ([]byte, error) {
	if o.Kind != "export" || o.ID == "" || o.Manifest != p.Manifest || o.Host.Platform != p.Platform || o.Image != p.ID && o.Image != p.Manifest {
		return nil, access.ErrInvalid
	}
	h := sha256.New()
	name := imageFile(o.Binding.Actor.Space, o.ProjectID, o.ID)
	var n int64
	err := s.Bus.DB.PublishFile(imageDirectory, name, func(f *os.File) error {
		var err error
		n, err = domain.SealBlocks(ctx, f, s.box, imageScope(*o), func(w io.Writer) error {
			return img.WriteArchive(ctx, io.MultiWriter(w, h), p)
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	o.PackageID = o.ID
	o.Bytes = n
	o.Digest = "sha256:" + hex.EncodeToString(h.Sum(nil))
	return s.box.Seal(nil, nil, imageHeader(*o), contextData(*o)), nil
}

// Always reconstruct and verify a tagless archive before opening Docker's
// load endpoint. The previous inline representation remains readable.
func (s *Service) openImage(ctx context.Context, o operation, sealed []byte) (domain.Image, error) {
	if o.Kind != "export" || o.PackageID != o.ID || o.Bytes <= 0 || !domain.Digest(o.Digest) || !domain.Digest(o.Manifest) || len(sealed) > domain.MaxPackage+s.box.Overhead() {
		return domain.Image{}, access.ErrConflict
	}
	raw, err := s.box.Open(nil, nil, sealed, contextData(o))
	if err != nil {
		return domain.Image{}, access.ErrConflict
	}
	defer clear(raw)
	var src io.Reader
	if bytes.Equal(raw, imageHeader(o)) {
		f, err := s.Bus.DB.OpenStored(imageDirectory, imageFile(o.Binding.Actor.Space, o.ProjectID, o.ID))
		if err != nil {
			return domain.Image{}, access.ErrConflict
		}
		defer f.Close()
		src = domain.OpenBlocks(ctx, f, s.box, imageScope(o), o.Bytes)
	} else {
		if int64(len(raw)) != o.Bytes {
			return domain.Image{}, access.ErrConflict
		}
		src = bytes.NewReader(raw)
	}
	h := sha256.New()
	img, err := domain.StageArchive(ctx, io.TeeReader(src, h), o.Manifest, o.Host.Platform)
	if err != nil {
		return domain.Image{}, access.ErrConflict
	}
	pin := img.Pin(o.Host.Platform)
	if "sha256:"+hex.EncodeToString(h.Sum(nil)) != o.Digest || pin.Manifest != o.Manifest || o.Image != pin.ID && o.Image != pin.Manifest {
		img.Close()
		return domain.Image{}, access.ErrConflict
	}
	return img, nil
}

func (s *Service) discardImage(o operation) {
	root, err := s.Bus.DB.Files(imageDirectory)
	if err == nil {
		defer root.Close()
		_ = root.Remove(imageFile(o.Binding.Actor.Space, o.ProjectID, o.ID))
	}
}

// RecoverImages is run exclusively at startup. Never delete unknown files
// or damage that still belongs to a package, even if it cannot be opened.
func (s *Service) RecoverImages(ctx context.Context) error {
	rows, err := s.Bus.DB.Read().QueryContext(ctx, "SELECT space_id,project_id,id FROM containers_packages")
	if err != nil {
		return err
	}
	defer rows.Close()
	keep := map[string]bool{}
	for rows.Next() {
		var space, project, id string
		if err := rows.Scan(&space, &project, &id); err != nil {
			return err
		}
		keep[imageFile(space, project, id)] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	root, err := s.Bus.DB.Files(imageDirectory)
	if err != nil {
		return err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	owned := regexp.MustCompile(`^[0-9a-f]{64}\.mxc$`)
	for _, e := range entries {
		if e.Type().IsRegular() && owned.MatchString(e.Name()) && !keep[e.Name()] {
			if err := root.Remove(e.Name()); err != nil {
				return err
			}
		}
	}
	return nil
}
