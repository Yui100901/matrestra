// Package blob holds immutable delivery streams under the snapshot tree.
// A file is not addressable through the application until its small reference
// commits in the owner's transaction. Only server-generated IDs name files.
package blob

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"io/fs"
	"os"
	"regexp"
	"runtime"

	"github.com/Yui100901/matrestra/internal/platform/store"
)

const (
	chunkSize = 256 << 10
	directory = "delivery-v1"
	// Neither an old Git tar (non-empty path or zero block) nor JSON starts
	// with this prefix. A corrupt version must not fall through as legacy.
	magic   = "\x00MXD"
	version = 1
	RefSize = len(magic) + 1 + 8 + sha256.Size
)

var ErrIntegrity = errors.New("delivery content failed verification")

// Key is computed from the already authorized parent row, never from a
// client path or a filename embedded in the stored value.
type Key struct {
	Space, ID string
	Artifact  bool
}

func (k Key) name() string {
	t := "source"
	if k.Artifact {
		t = "artifact"
	}
	v := sha256.Sum256([]byte(t + "\x00" + k.Space + "\x00" + k.ID))
	return hex.EncodeToString(v[:]) + ".mxd"
}

func Inline(data []byte) bool { return !bytes.HasPrefix(data, []byte(magic)) }

func Describe(data []byte) (int64, string, error) {
	if len(data) != RefSize || Inline(data) || data[len(magic)] != version {
		return 0, "", ErrIntegrity
	}
	n := int64(binary.BigEndian.Uint64(data[len(magic)+1:]))
	if n < 0 {
		return 0, "", ErrIntegrity
	}
	return n, hex.EncodeToString(data[RefSize-sha256.Size:]), nil
}

type writer struct {
	ctx  context.Context
	file *os.File
	sum  hash.Hash
	buf  []byte
	size int64
}

func (w *writer) flush() error {
	if len(w.buf) == 0 {
		return nil
	}
	var prefix [4 + sha256.Size]byte
	binary.BigEndian.PutUint32(prefix[:4], uint32(len(w.buf)))
	digest := sha256.Sum256(w.buf)
	copy(prefix[4:], digest[:])
	if _, err := w.file.Write(prefix[:]); err != nil {
		return err
	}
	if _, err := w.file.Write(w.buf); err != nil {
		return err
	}
	w.sum.Write(w.buf)
	w.size += int64(len(w.buf))
	w.buf = w.buf[:0]
	return nil
}

func (w *writer) Write(p []byte) (int, error) {
	written := 0
	for len(p) > 0 {
		if err := w.ctx.Err(); err != nil {
			return written, err
		}
		n := min(len(p), chunkSize-len(w.buf))
		w.buf = append(w.buf, p[:n]...)
		written += n
		p = p[n:]
		if len(w.buf) == chunkSize {
			if err := w.flush(); err != nil {
				return written, err
			}
		}
	}
	return written, nil
}

// Put runs outside the database writer. Callers remove the file if the
// referencing transaction does not commit. Never replace an existing stream.
func (k Key) Put(ctx context.Context, db *store.DB, write func(io.Writer) error) ([]byte, error) {
	root, err := db.Files(directory)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	name := k.name()
	file, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			file.Close()
			root.Remove(name)
		}
	}()
	w := writer{ctx: ctx, file: file, sum: sha256.New(), buf: make([]byte, 0, chunkSize)}
	if err := write(&w); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := w.flush(); err != nil {
		return nil, err
	}
	if err := errors.Join(file.Sync(), file.Close()); err != nil {
		return nil, err
	}
	if runtime.GOOS != "windows" {
		dir, err := root.Open(".")
		if err != nil {
			return nil, err
		}
		if err := errors.Join(dir.Sync(), dir.Close()); err != nil {
			return nil, err
		}
	}
	ref := append([]byte(magic), version)
	ref = binary.BigEndian.AppendUint64(ref, uint64(w.size))
	keep = true
	return w.sum.Sum(ref), nil
}

func (k Key) Remove(db *store.DB) error {
	root, err := db.Files(directory)
	if err != nil {
		return err
	}
	defer root.Close()
	err = root.Remove(k.name())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

var owned = regexp.MustCompile(`^[0-9a-f]{64}\.mxd$`)

// Recover is only called during exclusive startup, before the first request
// or worker. Preserve unknown files and everything named by a parent row,
// including a damaged parent that may need manual recovery.
func Recover(db *store.DB, live []Key) error {
	root, err := db.Files(directory)
	if err != nil {
		return err
	}
	defer root.Close()
	keep := make(map[string]bool, len(live))
	for _, key := range live {
		keep[key.name()] = true
	}
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.Type().IsRegular() || !owned.MatchString(e.Name()) || keep[e.Name()] {
			continue
		}
		if err := root.Remove(e.Name()); err != nil {
			return err
		}
	}
	return nil
}
