package blob

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yui100901/matrestra/internal/platform/store"
)

func storage(t *testing.T) (*store.DB, string, []byte) {
	t.Helper()
	dir := t.TempDir()
	key := make([]byte, 32)
	rand.Read(key)
	db, err := store.Open(t.Context(), filepath.Join(dir, "live"), key)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db, dir, key
}
func put(t *testing.T, db *store.DB, k Key, p []byte) []byte {
	t.Helper()
	ref, err := k.Put(t.Context(), db, func(w io.Writer) error {
		for len(p) > 0 {
			n := min(len(p), 9719)
			if _, err := w.Write(p[:n]); err != nil {
				return err
			}
			p = p[n:]
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return ref
}
func get(db *store.DB, k Key, ref []byte) ([]byte, error) {
	r, err := k.Open(context.Background(), db, ref)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}
func TestDeliveryStreams(t *testing.T) {
	db, _, _ := storage(t)
	for _, n := range []int{0, 1, chunkSize - 1, chunkSize, chunkSize + 1, chunkSize*5 + 41} {
		data := make([]byte, n)
		rand.Read(data)
		k := Key{Space: "east", ID: rand.Text()}
		ref := put(t, db, k, data)
		length, digest, err := Describe(ref)
		sum := sha256.Sum256(data)
		if err != nil || length != int64(n) || digest != hex.EncodeToString(sum[:]) {
			t.Fatal(n, err)
		}
		if _, err := k.Put(t.Context(), db, func(w io.Writer) error { return nil }); !errors.Is(err, os.ErrExist) {
			t.Fatal("replaced live stream", err)
		}
		for _, other := range []Key{{Space: "west", ID: k.ID}, {Space: k.Space, ID: k.ID, Artifact: true}} {
			if _, err := get(db, other, ref); err == nil {
				t.Fatal("crossed scope")
			}
		}
		if out, err := get(db, k, ref); err != nil || !bytes.Equal(out, data) {
			t.Fatal("round trip", n, err)
		}
		for _, i := range []int{len(magic), len(magic) + 8, RefSize - 1} {
			corrupt := bytes.Clone(ref)
			corrupt[i] ^= 1
			if _, err := get(db, k, corrupt); !errors.Is(err, ErrIntegrity) {
				t.Fatal("changed descriptor", i, err)
			}
		}
		if err := k.Remove(db); err != nil {
			t.Fatal(err)
		}
	}
}
func TestInterruptedAndDamagedDelivery(t *testing.T) {
	db, dir, _ := storage(t)
	ctx := t.Context()
	k := Key{Space: "east", ID: "a", Artifact: true}
	data := bytes.Repeat([]byte{42}, 2*chunkSize+9)
	name := filepath.Join(dir, "live", "files", directory, k.name())
	started, cancel := context.WithCancel(ctx)
	_, err := k.Put(started, db, func(w io.Writer) error {
		if _, err := w.Write(data); err != nil {
			return err
		}
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(name); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("partial file", err)
	}
	_, err = k.Put(ctx, db, func(w io.Writer) error { _, _ = w.Write(data); return io.ErrUnexpectedEOF })
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	ref := put(t, db, k, data)
	original, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range [][]byte{original[:3], original[:len(original)-1], append(bytes.Clone(original), 1)} {
		if err := os.WriteFile(name, p, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := get(db, k, ref); !errors.Is(err, ErrIntegrity) {
			t.Fatal("accepted wrong length", err)
		}
	}
	original[chunkSize+100] ^= 1
	if err := os.WriteFile(name, original, 0600); err != nil {
		t.Fatal(err)
	}
	p, err := get(db, k, ref)
	if !errors.Is(err, ErrIntegrity) || len(p) != chunkSize {
		t.Fatal("exposed damaged chunk", len(p), err)
	}
}
func TestDeliveryBackupRestoreAndRecovery(t *testing.T) {
	db, dir, key := storage(t)
	source, artifact, orphan := Key{"s", "same", false}, Key{"s", "same", true}, Key{"s", "crash", true}
	data := bytes.Repeat([]byte("repository"), chunkSize)
	a := put(t, db, source, data)
	b := put(t, db, artifact, []byte("app"))
	c := put(t, db, orphan, data)
	if err := Recover(db, []Key{source, artifact}); err != nil {
		t.Fatal(err)
	}
	if _, err := get(db, orphan, c); err == nil {
		t.Fatal("orphan survived")
	}
	ctx := t.Context()
	snap, copy := filepath.Join(dir, "backup"), filepath.Join(dir, "restore")
	if err := db.Backup(ctx, snap, key, nil, store.Settings{Listen: "127.0.0.1:7331"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Verify(ctx, snap, key, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.Restore(ctx, snap, copy, key, nil); err != nil {
		t.Fatal(err)
	}
	fresh, err := store.Open(ctx, copy, key)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	if p, err := get(fresh, source, a); err != nil || !bytes.Equal(p, data) {
		t.Fatal("restored lock", err)
	}
	if p, err := get(fresh, artifact, b); err != nil || string(p) != "app" {
		t.Fatal("restored artifact", err)
	}
	if p, err := get(fresh, source, []byte("tar")); err != nil || string(p) != "tar" {
		t.Fatal("old lock", err)
	}
	if err := os.Truncate(filepath.Join(snap, "files", directory, source.name()), 7); err != nil {
		t.Fatal(err)
	}
	if err := store.Verify(ctx, snap, key, nil); err == nil {
		t.Fatal("truncated backup")
	}
}
