package gitstore

import (
	"archive/tar"
	"context"
	"errors"
	"io"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
)

// Only the failure stage crosses the interactive checkout boundary. Keep
// Git stderr, filesystem paths, credential details and ref names private.
var (
	ErrGitClient = errors.New("git executable unavailable")
	ErrScratch   = errors.New("source scratch space unavailable")
	ErrTree      = errors.New("invalid source tree or submodule mapping")
	ErrObject    = errors.New("source or LFS object unavailable")
	ErrArchive   = errors.New("source archive storage unavailable")
)

type file struct {
	name               string
	mode, offset, size int64
}

// Workspace holds only the index in memory. Spool raw bytes in checkout
// order so that all repos and submodules can later be merged in canonical
// tar order without keeping their Git directories or credentials alive.
type Workspace struct {
	ctx    context.Context
	f      *os.File
	files  []file
	offset int64
	buf    []byte
}

func NewWorkspace(ctx context.Context) (*Workspace, error) {
	f, err := os.CreateTemp("", "matrestra-objects-*")
	if err != nil {
		return nil, ErrScratch
	}
	return &Workspace{ctx: ctx, f: f, buf: make([]byte, 128<<10)}, nil
}
func (w *Workspace) Close() {
	_ = w.f.Close()
	_ = os.Remove(w.f.Name())
}
func (w *Workspace) Count() int { return len(w.files) }

func (w *Workspace) add(name string, mode, size int64, input io.Reader) error {
	if !domain.Relative(name) || mode != 0644 && mode != 0755 || size < 0 {
		return ErrTree
	}
	start := w.offset
	for n := size; n > 0; {
		if err := w.ctx.Err(); err != nil {
			return err
		}
		part := w.buf[:min(n, int64(len(w.buf)))]
		if _, err := io.ReadFull(input, part); err != nil {
			return ErrObject
		}
		if _, err := w.f.Write(part); err != nil {
			return ErrScratch
		}
		n -= int64(len(part))
	}
	w.files = append(w.files, file{name, mode, start, size})
	w.offset += size
	return nil
}

// Archive preserves the old tar bytes, including ordering, file modes,
// zero timestamps and the final blocks. Reject file/directory collisions
// across checkout roots even when they differ in case.
func (w *Workspace) Archive(dst io.Writer) error {
	slices.SortFunc(w.files, func(a, b file) int { return strings.Compare(a.name, b.name) })
	names := make(map[string]bool, len(w.files))
	for _, f := range w.files {
		id := strings.ToLower(f.name)
		if names[id] {
			return ErrTree
		}
		names[id] = true
	}
	tw := tar.NewWriter(dst)
	for _, f := range w.files {
		if err := w.ctx.Err(); err != nil {
			return err
		}
		for dir := path.Dir(strings.ToLower(f.name)); dir != "."; dir = path.Dir(dir) {
			if names[dir] {
				return ErrTree
			}
		}
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Typeflag: tar.TypeReg, Mode: f.mode, Size: f.size}); err != nil {
			return ErrArchive
		}
		src := io.NewSectionReader(w.f, f.offset, f.size)
		n, err := io.CopyBuffer(tw, src, w.buf)
		if err != nil || n != f.size {
			return ErrArchive
		}
	}
	if err := tw.Close(); err != nil {
		return ErrArchive
	}
	return nil
}
