package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"path"

	"github.com/Yui100901/matrestra/api"
)

// Measurement uses the original tree-v1 identity. It deliberately excludes
// transport framing and records the executable bit separately for files.
type Measurement struct {
	Digest     string
	Bytes      int64
	Entries    int
	Executable bool
}

func (m Measurement) Matches(a api.Artifact) bool {
	return m.Digest == a.Digest && m.Bytes == a.Bytes && m.Entries == a.Entries && m.Executable == a.Executable && Platform(a.Platform)
}

// Inspect consumes one product up to its end marker. The caller checks for
// end-of-stream or continues with the next declared product. An optional
// sink receives only a single executable's body, never the frame bytes.
func Inspect(r io.Reader, kind string, sink io.Writer) (Measurement, error) {
	return inspect(r, kind, sink, nil)
}

// InspectProduct validates the transferred bytes, never a second filtered
// view. Receiving even one excluded entry invalidates the whole workspace.
func InspectProduct(r io.Reader, product api.BuildProduct, exclude []string, dst io.Writer) (Measurement, error) {
	filter, err := WorkspacePaths([]api.BuildProduct{product}, exclude)
	if err != nil {
		return Measurement{}, err
	}
	if filter == nil {
		return Inspect(r, product.Kind, dst)
	}
	if dst != nil {
		return Measurement{}, ErrFrame
	}
	return InspectDirectory(r, func(e Entry, _ io.Reader) error {
		if filter.Excludes(e.Path) {
			return ErrWorkspaceExcluded
		}
		return nil
	})
}

// InspectDirectory authenticates the complete tree, including entries the
// visitor chooses to skip. Consumers must wait for a successful result and
// verify the measurement before publishing any data derived from the tree.
func InspectDirectory(r io.Reader, visit func(Entry, io.Reader) error) (Measurement, error) {
	return inspect(r, "directory", nil, visit)
}

func inspect(r io.Reader, kind string, sink io.Writer, visit func(Entry, io.Reader) error) (Measurement, error) {
	var m Measurement
	if kind != "file" && kind != "directory" || sink != nil && kind != "file" {
		return m, ErrFrame
	}
	tree := sha256.New()
	tree.Write([]byte("tree-v1\x00"))
	dirs := map[string]bool{".": true}
	var prior string
	buf := make([]byte, 128<<10)
	err := Walk(r, func(e Entry, body io.Reader) error {
		if kind == "file" {
			if m.Entries != 0 || e.Directory || e.Path != "" || sink != nil && !e.Executable {
				return ErrFrame
			}
			m.Executable = e.Executable
		} else {
			if e.Path <= prior || !dirs[path.Dir(e.Path)] {
				return ErrFrame
			}
			prior = e.Path
		}
		m.Entries++
		if e.Directory {
			dirs[e.Path] = true
			fmt.Fprintf(tree, "D\x00%s\x00", e.Path)
			if visit != nil {
				return visit(e, body)
			}
			return nil
		}
		if e.Size > math.MaxInt64-m.Bytes {
			return ErrFrame
		}
		m.Bytes += e.Size
		h := sha256.New()
		var dst io.Writer = h
		if sink != nil {
			dst = io.MultiWriter(h, sink)
		}
		entry := &io.LimitedReader{R: body, N: e.Size}
		if visit != nil {
			entry.R = io.TeeReader(body, dst)
			if err := visit(e, entry); err != nil {
				return err
			}
			dst = io.Discard
		}
		_, err := io.CopyBuffer(dst, entry, buf)
		if err != nil {
			return err
		}
		if entry.N != 0 {
			return ErrFrame
		}
		if kind == "file" {
			m.Digest = hex.EncodeToString(h.Sum(nil))
			return nil
		}
		mode := "F"
		if e.Executable {
			mode = "X"
		}
		fmt.Fprintf(tree, "%s\x00%s\x00%x\x00", mode, e.Path, h.Sum(nil))
		return nil
	})
	if err != nil {
		return Measurement{}, err
	}
	if kind == "directory" {
		m.Digest = hex.EncodeToString(tree.Sum(nil))
	} else if m.Entries != 1 {
		return Measurement{}, ErrFrame
	}
	return m, nil
}
