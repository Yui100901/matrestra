package executor

import (
	"errors"
	"io"
	"os"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/wire"
	"github.com/Yui100901/matrestra/internal/platform/target"
	"golang.org/x/sys/unix"
)

// Stage uses the same frame decoder as the controller. A directory must
// precede its children; all files and directories are exclusively created.
func unpack(slot target.Dir, kind string, in io.Reader) error {
	return unpackFiltered(slot, kind, in, nil)
}

func unpackFiltered(slot target.Dir, kind string, in io.Reader, filter domain.WorkspaceFilter) error {
	switch kind {
	case "directory":
		if err := slot.Mkdir(".incoming"); err != nil {
			return err
		}
	case "file":
	default:
		return target.ErrUnsafe
	}
	seen := false
	prior := ""
	err := domain.Walk(in, func(e domain.Entry, data io.Reader) error {
		if kind == "file" {
			if seen || e.Directory || e.Path != "" {
				return target.ErrUnsafe
			}
			seen = true
			return slot.Write(".incoming", data, e.Size, e.Executable, true)
		}
		if filter.Excludes(e.Path) {
			return domain.ErrWorkspaceExcluded
		}
		if e.Path <= prior {
			return target.ErrUnsafe
		}
		prior = e.Path
		parts := strings.Split(e.Path, "/")
		dir, err := slot.Walk(append([]string{".incoming"}, parts[:len(parts)-1]...), false)
		if err != nil {
			return err
		}
		defer dir.Close()
		name := parts[len(parts)-1]
		if e.Directory {
			return dir.Mkdir(name)
		}
		return dir.Write(name, data, e.Size, e.Executable, true)
	})
	if err != nil {
		return err
	}
	if kind == "file" && !seen {
		return target.ErrUnsafe
	}
	return domain.EndOfStream(in)
}

func targetFailure(err error) string {
	if full(err) {
		return "target_full"
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return "incomplete"
	}
	var errno unix.Errno
	if errors.As(err, &errno) {
		return "target_io"
	}
	return "invalid_content"
}

func marker(d target.Dir, name string) error {
	return d.Write(name, strings.NewReader(""), 0, false, true)
}

// Only clean a private staging attempt. Walk parents with O_NOFOLLOW on
// every visit. An arbitrary leaf (including a symlink) is unlinked, not read.
func discard(slot target.Dir, name string) error {
	type item struct {
		parts   []string
		visited bool
	}
	todo := []item{{parts: []string{name}}}
	for len(todo) != 0 {
		last := len(todo) - 1
		q := todo[last]
		todo = todo[:last]
		err := func() error {
			n := len(q.parts) - 1
			d, err := slot.Walk(q.parts[:n], false)
			if err != nil {
				return err
			}
			defer d.Close()
			leaf := q.parts[n]
			st, err := d.StatAt(leaf)
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			if st.Mode&unix.S_IFMT != unix.S_IFDIR {
				return unix.Unlinkat(d.FD(), leaf, 0)
			}
			if q.visited {
				return unix.Unlinkat(d.FD(), leaf, unix.AT_REMOVEDIR)
			}
			child, err := d.Walk([]string{leaf}, false)
			if err != nil {
				return err
			}
			defer child.Close()
			names, err := child.Readdirnames(-1)
			if err != nil {
				return err
			}
			q.visited = true
			todo = append(todo, q)
			for _, p := range names {
				todo = append(todo, item{parts: append(q.parts[:n+1:n+1], p)})
			}
			return nil
		}()
		if err != nil {
			return err
		}
	}
	return slot.Sync()
}

func stage(d target.Dir, request wire.Transfer, active api.DeployBaseline, source io.Reader) (wire.Receipt, error) {
	expected := request.Expected
	err := unpack(d, expected.Kind, source)
	if err == nil {
		var got api.DeployBaseline
		got, err = inspect(d, expected.Slot, ".incoming")
		if err == nil && got != expected {
			err = target.ErrUnsafe
		}
	}
	if err == nil {
		body, ok := domain.EnvironmentFile(request.Variables)
		if !ok || int64(len(body)) != request.EnvironmentSize || domain.EnvironmentDigest([]byte(body)) != request.EnvironmentDigest {
			err = target.ErrUnsafe
		} else {
			err = d.Write(".env", strings.NewReader(body), request.EnvironmentSize, false, true)
		}
	}
	if err == nil {
		err = unix.Renameat(d.FD(), ".incoming", d.FD(), "payload")
	}
	if err == nil {
		err = d.Sync()
	}
	if err == nil {
		return wire.Receipt{State: "staged", Actual: active}, nil
	}

	// Keep the slot as a fence even on failed transmission. An abort is
	// definitive only after cleanup and a durable tombstone.
	for _, path := range []string{".incoming", "payload", ".env"} {
		if e := discard(d, path); e != nil {
			return wire.Receipt{}, e
		}
	}
	if e := marker(d, "aborted"); e != nil {
		return wire.Receipt{}, e
	}
	return wire.Receipt{State: "aborted", Actual: active, Reason: targetFailure(err)}, nil
}
