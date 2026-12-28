package store

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func (b *InstanceBackups) verified(ctx context.Context, id string, key []byte) (string, manifest, error) {
	instance, err := b.identity(ctx, key)
	if err != nil {
		return "", manifest{}, err
	}
	dir, err := b.directory(false)
	if err != nil {
		return "", manifest{}, err
	}
	m, err := readOnline(dir, id, instance, key)
	if err != nil {
		return "", manifest{}, err
	}
	path := filepath.Join(dir, id)
	if err := verifyIn(ctx, path, key, b.Schemas, dir); err != nil {
		return "", manifest{}, err
	}
	return path, m, ctx.Err()
}

func (b *InstanceBackups) Verify(ctx context.Context, id string, key []byte) (BackupRecord, error) {
	_, m, err := b.verified(ctx, id, key)
	if err != nil {
		return BackupRecord{}, err
	}
	return *m.Online, nil
}

// BackupArchive owns a private temporary file. No bytes reach the caller
// unless both the CLI verification and the actual archived members passed.
type BackupArchive struct {
	file *os.File
	Size int64
}

func (a *BackupArchive) Read(p []byte) (int, error) { return a.file.Read(p) }
func (a *BackupArchive) Close() error               { return errors.Join(a.file.Close(), os.Remove(a.file.Name())) }

func (b *InstanceBackups) Export(ctx context.Context, id string, key []byte) (*BackupArchive, error) {
	path, m, err := b.verified(ctx, id, key)
	if err != nil {
		return nil, err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".archive-")
	if err != nil {
		return nil, err
	}
	archive := &BackupArchive{file: file}
	ok := false
	defer func() {
		if !ok {
			_ = archive.Close()
		}
	}()
	z := gzip.NewWriter(file)
	t := tar.NewWriter(z)
	if err := writeArchive(ctx, path, t, m, key); err != nil {
		return nil, err
	}
	if err := errors.Join(t.Close(), z.Close()); err != nil {
		return nil, err
	}
	archive.Size, err = file.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, err
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	ok = true
	return archive, nil
}

func writeArchive(ctx context.Context, path string, t *tar.Writer, m manifest, key []byte) error {
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	meta, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	// Require the exact original signed envelope. Recomputing this expected
	// value must never turn the export endpoint into a signing oracle.
	for name, expected := range map[string][]byte{metadata: meta, signature: []byte(mac(key, "snapshot-v1", meta))} {
		info, err := root.Lstat(name)
		if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(expected)) {
			return ErrSnapshot
		}
		content, err := root.ReadFile(name)
		if err != nil || !bytes.Equal(content, expected) {
			return ErrSnapshot
		}
		if err := t.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(content))}); err != nil {
			return err
		}
		if _, err := t.Write(content); err != nil {
			return err
		}
	}
	var total int64
	for _, name := range slices.Sorted(maps.Keys(m.Digests)) {
		n, err := archiveMember(ctx, t, root, name, m.Digests[name])
		if err != nil {
			return err
		}
		total += n
	}
	if total != m.Online.Bytes {
		return ErrSnapshot
	}
	return ctx.Err()
}

func openSnapshotMember(root *os.Root, name string) (*os.File, int64, error) {
	local, err := filepath.Localize(name)
	if err != nil {
		return nil, 0, ErrSnapshot
	}
	if name != DatabaseFile && name != configuration {
		parts := strings.Split(name, "/")
		if len(parts) != 3 || parts[0] != "files" {
			return nil, 0, ErrSnapshot
		}
		for _, p := range []string{"files", filepath.Dir(local)} {
			if info, err := root.Lstat(p); err != nil || !info.IsDir() {
				return nil, 0, ErrSnapshot
			}
		}
	}
	info, err := root.Lstat(local)
	if err != nil || !info.Mode().IsRegular() {
		return nil, 0, ErrSnapshot
	}
	f, err := root.Open(local)
	if err != nil {
		return nil, 0, err
	}
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		f.Close()
		return nil, 0, ErrSnapshot
	}
	return f, info.Size(), nil
}

func archiveMember(ctx context.Context, t *tar.Writer, root *os.Root, name, expected string) (int64, error) {
	f, size, err := openSnapshotMember(root, name)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	if err := t.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: size}); err != nil {
		return 0, err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(t, h), contextFile{ctx, f})
	if err != nil || n != size || hex.EncodeToString(h.Sum(nil)) != expected {
		return 0, ErrSnapshot
	}
	return n, nil
}
