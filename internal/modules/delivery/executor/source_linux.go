package executor

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/target"
	"golang.org/x/sys/unix"
)

func full(err error) bool {
	return errors.Is(err, unix.ENOSPC) || errors.Is(err, unix.EDQUOT)
}

func sourceFailure(err error) string {
	if full(err) {
		return "source_full"
	}
	var errno unix.Errno
	if errors.As(err, &errno) && errno != unix.EEXIST && errno != unix.ENOTDIR && errno != unix.ELOOP {
		return "source_io"
	}
	return "source_invalid"
}

// Check the exact, bounded tar stream including padding and the end of stdin
// before the script is allowed to start. Never allocate an archive-sized buffer.
func checkout(root target.Dir, source io.Reader, size int64, digest string) error {
	if size == 0 && digest == "" {
		return domain.EndOfStream(source)
	}
	if size < 1024 || size%512 != 0 || len(digest) != 64 {
		return target.ErrUnsafe
	}
	limited := &io.LimitedReader{R: source, N: size}
	sum := sha256.New()
	data := io.TeeReader(limited, sum)
	tr := tar.NewReader(data)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg || h.Size < 0 || h.Size > limited.N || h.Mode != 0644 && h.Mode != 0755 || !domain.Relative(h.Name) {
			return target.ErrUnsafe
		}
		for k := range h.PAXRecords {
			if strings.HasPrefix(k, "GNU.sparse.") {
				return target.ErrUnsafe
			}
		}
		parts := strings.Split(h.Name, "/")
		parent, err := root.Walk(parts[:len(parts)-1], true)
		if err != nil {
			return err
		}
		err = parent.Write(parts[len(parts)-1], tr, h.Size, h.Mode == 0755, false)
		parent.Close()
		if err != nil {
			return err
		}
	}
	if _, err := io.Copy(io.Discard, data); err != nil {
		return err
	}
	if limited.N != 0 || hex.EncodeToString(sum.Sum(nil)) != digest {
		return target.ErrUnsafe
	}
	return domain.EndOfStream(source)
}

// The immutable directory stream has a different framing from a Git tar.
// Materialize below the fresh job directory first, then verify the actual
// filesystem tree (including empty directories and executable flags) before
// the user's script or any output capture can start.
func restoreWorkspace(base target.Dir, in io.Reader, digest string, filter domain.WorkspaceFilter) error {
	if len(digest) != 64 {
		return target.ErrUnsafe
	}
	if err := unpackFiltered(base, "directory", in, filter); err != nil {
		return err
	}
	actual, err := scan(base, ".incoming", "directory", nil)
	if err != nil {
		return err
	}
	if actual.Digest != digest {
		return target.ErrUnsafe
	}
	return unix.Renameat2(base.FD(), ".incoming", base.FD(), "work", unix.RENAME_NOREPLACE)
}
