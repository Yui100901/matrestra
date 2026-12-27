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
		n, err := io.CopyBuffer(dst, body, buf)
		if err != nil {
			return err
		}
		if n != e.Size {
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
