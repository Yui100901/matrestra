package domain

import (
	"archive/tar"
	"bytes"
	"cmp"
	"errors"
	"io"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrVolume = errors.New("unsupported or inconsistent volume")

const (
	MaxVolume  = 32 << 20
	MaxEntries = 4096
	MaxTar     = MaxVolume + MaxEntries*2048
	Payload    = "/payload"
)

// Paths are relative to a fresh named volume. The root directory is ".".
// Only ordinary files and explicit directories are representable.
type Entry struct {
	Path           string
	Directory      bool
	Mode, UID, GID int
	Modified       int64
	Data           []byte
}

type Tree []Entry

func (t Tree) Check() (int, error) {
	if len(t) == 0 || len(t) > MaxEntries || t[0].Path != "." || !t[0].Directory {
		return 0, ErrVolume
	}
	dirs := map[string]bool{}
	size := 0
	for i, e := range t {
		if e.Mode < 0 || e.Mode > 0777 || e.UID < 0 || e.GID < 0 || e.UID >= 1<<31-1 || e.GID >= 1<<31-1 ||
			e.Modified < 0 || e.Modified > 1<<33-1 || len(e.Path) > 512 || !utf8.ValidString(e.Path) || strings.ContainsAny(e.Path, "\n\r") ||
			(i > 0 && (!validPath(e.Path) || !dirs[path.Dir(e.Path)] || i > 1 && e.Path <= t[i-1].Path)) {
			return 0, ErrVolume
		}
		if e.Directory {
			if len(e.Data) != 0 || e.Modified != 0 {
				return 0, ErrVolume
			}
			dirs[e.Path] = true
		}
		size += len(e.Data)
		if size > MaxVolume {
			return 0, ErrVolume
		}
	}
	return size, nil
}

func ReadVolume(b []byte) (Tree, error) {
	if len(b) > MaxTar {
		return nil, ErrVolume
	}
	var t Tree
	r := tar.NewReader(bytes.NewReader(b))
	size := int64(0)
	for {
		h, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil || len(t) >= MaxEntries || h.Size < 0 || h.Size > MaxVolume-size || len(h.Xattrs) != 0 || h.Linkname != "" {
			return nil, ErrVolume
		}
		for k := range h.PAXRecords {
			switch k {
			case "path", "mtime", "atime", "ctime":
			default:
				return nil, ErrVolume
			}
		}
		name := strings.TrimSuffix(h.Name, "/")
		if name == "payload" {
			name = "."
		} else if !strings.HasPrefix(name, "payload/") {
			return nil, ErrVolume
		} else {
			name = strings.TrimPrefix(name, "payload/")
		}
		e := Entry{Path: name, Mode: int(h.Mode), UID: h.Uid, GID: h.Gid}
		switch h.Typeflag {
		case tar.TypeDir:
			if h.Size != 0 {
				return nil, ErrVolume
			}
			e.Directory = true
		case tar.TypeReg:
			if strings.HasSuffix(h.Name, "/") {
				return nil, ErrVolume
			}
			size += h.Size
			e.Modified = h.ModTime.Unix()
			e.Data, err = io.ReadAll(r)
			if err != nil || int64(len(e.Data)) != h.Size {
				return nil, ErrVolume
			}
		default:
			return nil, ErrVolume
		}
		t = append(t, e)
	}
	slices.SortFunc(t, func(a, b Entry) int {
		if a.Path == "." && b.Path != "." {
			return -1
		}
		if b.Path == "." && a.Path != "." {
			return 1
		}
		return cmp.Compare(a.Path, b.Path)
	})
	if _, err := t.Check(); err != nil {
		return nil, err
	}
	return t, nil
}

// Produce a new archive, never forward an inbound tar header. Directory
// times vary when children are installed and are deliberately canonical.
func (t Tree) Archive() ([]byte, error) {
	if _, err := t.Check(); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	for _, e := range t {
		h := &tar.Header{Name: e.Path, Typeflag: tar.TypeReg, Mode: int64(e.Mode), Uid: e.UID, Gid: e.GID, ModTime: time.Unix(e.Modified, 0), Size: int64(len(e.Data))}
		if e.Directory {
			h.Typeflag = tar.TypeDir
			h.Name += "/"
		}
		if w.WriteHeader(h) != nil {
			return nil, ErrVolume
		}
		if _, err := w.Write(e.Data); err != nil {
			return nil, ErrVolume
		}
	}
	if w.Close() != nil || buf.Len() > MaxTar {
		return nil, ErrVolume
	}
	return buf.Bytes(), nil
}

func (t Tree) Digest() string {
	b, err := t.Archive()
	if err != nil {
		return ""
	}
	return Sum(b)
}
