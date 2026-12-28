// Package executor implements the Linux end of the delivery protocol.
package executor

import (
	"container/heap"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/target"
	"golang.org/x/sys/unix"
)

// Directory order is bytewise across the whole tree, not depth first.
// For example, a-1 belongs between a and a/file. No descriptor per ancestor.
type paths []string

func (p paths) Len() int           { return len(p) }
func (p paths) Less(i, j int) bool { return p[i] < p[j] }
func (p paths) Swap(i, j int)      { p[i], p[j] = p[j], p[i] }
func (p *paths) Push(v any)        { *p = append(*p, v.(string)) }
func (p *paths) Pop() any {
	n := len(*p) - 1
	v := (*p)[n]
	(*p)[n] = ""
	*p = (*p)[:n]
	return v
}

func children(f *os.File, prefix string, pending *paths, filter domain.WorkspaceFilter) error {
	for {
		names, err := f.Readdirnames(256)
		for _, name := range names {
			// Prune before path validation or Open. A .git directory is never
			// a legal artifact path, and excluded trees may contain links.
			if filter.Excludes(prefix + name) {
				continue
			}
			if !domain.Relative(name) {
				return target.ErrUnsafe
			}
			heap.Push(pending, prefix+name)
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// scan is shared by product capture and remote baseline inspection. It writes
// entry frames when out != nil. The caller writes the end marker and digest.
func scan(root target.Dir, name, kind string, out io.Writer) (api.DeployBaseline, error) {
	return scanFiltered(root, name, kind, out, nil)
}

func scanFiltered(root target.Dir, name, kind string, out io.Writer, filter domain.WorkspaceFilter) (api.DeployBaseline, error) {
	var result api.DeployBaseline
	if !domain.Relative(name) || (kind != "file" && kind != "directory") {
		return result, target.ErrUnsafe
	}
	result.Kind = kind
	tree := sha256.New()
	tree.Write([]byte("tree-v1\x00"))
	pending := paths{""}
	data := make([]byte, 128<<10)
	var digest []byte
	for len(pending) != 0 {
		rel := heap.Pop(&pending).(string)
		full := name
		if rel != "" {
			full += "/" + rel
		}
		parts := strings.Split(full, "/")
		parent, err := root.Walk(parts[:len(parts)-1], false)
		if err != nil {
			return result, err
		}
		f, st, err := parent.Open(parts[len(parts)-1])
		parent.Close()
		if err != nil {
			return result, err
		}
		e := domain.Entry{Path: rel, Directory: st.Mode&unix.S_IFMT == unix.S_IFDIR}
		if !e.Directory {
			e.Size = st.Size
			e.Executable = st.Mode&0111 != 0
		}
		if rel == "" && e.Directory != (kind == "directory") {
			f.Close()
			return result, target.ErrUnsafe
		}
		if rel == "" && e.Directory {
			err = children(f, "", &pending, filter)
		} else {
			if out != nil {
				err = e.Header(out)
			}
			if err == nil && e.Directory {
				fmt.Fprintf(tree, "D\x00%s\x00", rel)
				err = children(f, rel+"/", &pending, filter)
			} else if err == nil {
				h := sha256.New()
				var w io.Writer = h
				if out != nil {
					w = io.MultiWriter(h, out)
				}
				var n int64
				n, err = io.CopyBuffer(w, io.LimitReader(f, e.Size), data)
				if err == nil && n != e.Size {
					err = io.ErrUnexpectedEOF
				}
				if err == nil {
					digest = h.Sum(nil)
					mode := "F"
					if e.Executable {
						mode = "X"
					}
					if rel == "" {
						result.Executable = e.Executable
					}
					fmt.Fprintf(tree, "%s\x00%s\x00%x\x00", mode, rel, digest)
				}
			}
		}
		after, statErr := target.Stat(f)
		f.Close()
		if err != nil {
			return result, err
		}
		if statErr != nil || !target.Same(st, after) {
			return result, target.ErrUnsafe
		}
	}
	if kind == "directory" {
		digest = tree.Sum(nil)
	}
	result.Digest = hex.EncodeToString(digest)
	return result, nil
}
