package app

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/store"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func imageService(t *testing.T, db *store.DB) *Service {
	t.Helper()
	block, _ := aes.NewCipher(make([]byte, 32))
	box, _ := cipher.NewGCMWithRandomNonce(block)
	return &Service{Runtime: access.Runtime{Bus: &work.Bus{DB: db}}, box: box}
}

type imagePayload struct{}

func (imagePayload) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func testPackageImage(t *testing.T, n int64) (domain.Image, operation) {
	t.Helper()
	hash := sha256.New()
	if _, err := io.CopyN(hash, imagePayload{}, n); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("sha256:%x", hash.Sum(nil))
	config := []byte(fmt.Sprintf(`{"architecture":"amd64","os":"linux","rootfs":{"type":"layers","diff_ids":[%q]}}`, digest))
	meta := domain.Manifest{SchemaVersion: 2, MediaType: domain.OCI, Config: domain.Describe(domain.Config, config), Layers: []domain.Descriptor{{MediaType: domain.Raw, Size: n, Digest: digest}}}
	manifest, _ := json.Marshal(meta)
	img, err := domain.StageRegistry(t.Context(), manifest, domain.Sum(manifest), "linux/amd64", func(d domain.Descriptor) (io.ReadCloser, error) {
		if d.MediaType == domain.Config {
			return io.NopCloser(bytes.NewReader(config)), nil
		}
		return io.NopCloser(io.LimitReader(imagePayload{}, n)), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var o operation
	o.ID, o.ProjectID, o.Binding.Actor.Space, o.Kind = "abc", "project", "east", "export"
	o.Host.Platform = "linux/amd64"
	pin := img.Pin(o.Host.Platform)
	o.Image, o.Manifest = pin.ID, pin.Manifest
	return img, o
}

func TestImagePackageBackupAndRecovery(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	key := make([]byte, 32)
	db, err := store.Open(ctx, filepath.Join(root, "live"), key)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schemas := []store.Schema{{Definition: module.Definition{ID: "containers", Tables: []string{"containers_operations", "containers_packages", "containers_locks"}}, Files: os.DirFS("..")}}
	if err = db.Migrate(ctx, schemas); err != nil {
		t.Fatal(err)
	}
	s := imageService(t, db)
	img, o := testPackageImage(t, 2<<20+1)
	defer img.Close()
	pin := img.Pin(o.Host.Platform)
	var raw bytes.Buffer
	if err := img.WriteArchive(ctx, &raw, pin); err != nil {
		t.Fatal(err)
	}
	old := o
	inline, err := s.seal(&old, raw.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := s.openImage(ctx, old, inline)
	if err != nil || legacy.Pin(o.Host.Platform) != pin {
		t.Fatal("inline", err)
	}
	legacy.Close()
	ref, err := s.sealImage(ctx, &o, img, pin)
	if err != nil || len(ref) > 512 || o.Digest != old.Digest || o.Bytes != old.Bytes {
		t.Fatal("reference", len(ref), err)
	}
	if _, err := s.sealImage(ctx, &o, img, pin); err == nil {
		t.Fatal("overwrote an existing file")
	}
	other := o
	other.ProjectID = "another"
	if got, err := s.openImage(ctx, other, ref); err == nil {
		got.Close()
		t.Fatal("changed project")
	}
	other = o
	other.Bytes++
	if got, err := s.openImage(ctx, other, ref); err == nil {
		got.Close()
		t.Fatal("changed length")
	}
	if err = db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error { return storePackage(ctx, tx, o, ref) }); err != nil {
		t.Fatal(err)
	}
	orphan := o
	orphan.ID = "orphan"
	if _, err := s.sealImage(ctx, &orphan, img, pin); err != nil {
		t.Fatal(err)
	}
	if err := s.RecoverImages(ctx); err != nil {
		t.Fatal(err)
	}
	if got, err := db.OpenStored(imageDirectory, imageFile("east", "project", "orphan")); err == nil {
		got.Close()
		t.Fatal("unowned file")
	}
	snap, copyDir := filepath.Join(root, "snapshot"), filepath.Join(root, "copy")
	if err := db.Backup(ctx, snap, key, schemas, store.Settings{Listen: "127.0.0.1:7331"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Restore(ctx, snap, copyDir, key, schemas); err != nil {
		t.Fatal(err)
	}
	recovered, err := store.Open(ctx, copyDir, key)
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.Close()
	s = imageService(t, recovered)
	if err := recovered.Read().QueryRowContext(ctx, "SELECT ciphertext FROM containers_packages WHERE id='abc'").Scan(&ref); err != nil {
		t.Fatal(err)
	}
	if err := s.RecoverImages(ctx); err != nil {
		t.Fatal(err)
	}
	restored, err := s.openImage(ctx, o, ref)
	if err != nil || restored.Pin(o.Host.Platform) != pin {
		t.Fatal("recovered", err)
	}
	restored.Close()
	files, err := recovered.Files(imageDirectory)
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	name := imageFile(o.Binding.Actor.Space, o.ProjectID, o.ID)
	body, err := fs.ReadFile(files.FS(), name)
	if err != nil || len(body) <= raw.Len() || bytes.Contains(body, img.Config) || bytes.Contains(body, make([]byte, 4096)) {
		t.Fatal("unencrypted content", err)
	}
	body[len(body)-1] ^= 1
	if err = files.WriteFile(name, body, 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := s.openImage(ctx, o, ref); err == nil {
		got.Close()
		t.Fatal("accepted modified content")
	}
	if err := s.RecoverImages(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := files.Stat(name); err != nil {
		t.Fatal("deleted damaged but referenced file")
	}
}

func TestExportLargerThanInlinePackage(t *testing.T) {
	if testing.Short() {
		t.Skip("writes a full image package")
	}
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := imageService(t, db)
	img, o := testPackageImage(t, domain.MaxPackage+1)
	defer img.Close()
	p := img.Pin(o.Host.Platform)
	ref, err := s.sealImage(ctx, &o, img, p)
	if err != nil || o.Bytes <= domain.MaxPackage || len(ref) > 512 {
		t.Fatal("large image", o.Bytes, len(ref), err)
	}
	if err = img.Close(); err != nil {
		t.Fatal(err)
	}
	opened, err := s.openImage(ctx, o, ref)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	if opened.Pin(o.Host.Platform) != p || opened.Verify(p) != nil {
		t.Fatal("digest changed")
	}
	t.Log("encrypted archive", o.Bytes, "database bytes", len(ref))
}
