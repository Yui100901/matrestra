package gitstore

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
)

// CapacityError exposes counts only. It never includes path or Git output.
type CapacityError struct{ Check api.DeliveryCheck }

func (e *CapacityError) Error() string { return e.Check.Code }
func (e *CapacityError) Unwrap() error { return ErrSource }

type File struct {
	Path string
	Mode int64
	Data []byte
}
type Export struct {
	Pins  []api.RepoPin
	Files []File
}
type object struct {
	name, sha string
	size      int
	mode      int64
}

func (g repo) tree(ctx context.Context, sha string) ([]object, map[string]string, error) {
	raw, listErr := g.command(ctx, "", 2<<20, "ls-tree", "-rzl", sha)
	files := []object{}
	links := map[string]string{}
	total := 0
	for _, line := range bytes.Split(raw, []byte{0}) {
		if len(line) == 0 {
			continue
		}
		fields, name, ok := strings.Cut(string(line), "\t")
		cols := strings.Fields(fields)
		if !ok || !domain.Relative(name) || len(cols) != 4 || !domain.SHA(cols[2]) {
			return nil, nil, ErrSource
		}
		if cols[0] == "160000" && cols[1] == "commit" {
			links[name] = cols[2]
			continue
		}
		if (cols[0] != "100644" && cols[0] != "100755") || cols[1] != "blob" {
			return nil, nil, ErrSource
		}
		size, err := strconv.ParseInt(cols[3], 10, 64)
		if err != nil || size < 0 {
			return nil, nil, ErrSource
		}
		if check := domain.SourceLimit(len(files)+1, int64(total)+min(size, domain.MaxEstimate), true); check != nil {
			return nil, nil, &CapacityError{*check}
		}
		total += int(size)
		mode := int64(0644)
		if cols[0] == "100755" {
			mode = 0755
		}
		files = append(files, object{name, cols[2], int(size), mode})
	}
	if listErr != nil {
		return nil, nil, listErr
	}
	return files, links, nil
}
func (g repo) modules(ctx context.Context, sha string, links map[string]string, allowed []api.RepoModule, origins Registry, space string) error {
	if len(allowed) != len(links) {
		return ErrSource
	}
	if len(links) == 0 {
		return nil
	}
	raw, err := g.command(ctx, "", 65536, "config", "--null", "--blob", sha+":.gitmodules", "--get-regexp", `^submodule\..*\.(path|url)$`)
	if err != nil {
		return err
	}
	values := map[string]string{}
	for _, row := range bytes.Split(raw, []byte{0}) {
		if len(row) == 0 {
			continue
		}
		k, v, ok := strings.Cut(string(row), "\n")
		if !ok || v == "" || values[k] != "" {
			return ErrSource
		}
		values[k] = v
	}
	if len(values) != 2*len(links) {
		return ErrSource
	}
	for _, m := range allowed {
		o, ok := origins.Lookup(space, m.Origin)
		if !ok || o.Username != "" || links[m.Path] == "" {
			return ErrSource
		}
		match := false
		for k, p := range values {
			if strings.HasSuffix(k, ".path") && p == m.Path && values[strings.TrimSuffix(k, ".path")+".url"] == o.URL {
				match = true
			}
		}
		if !match {
			return ErrSource
		}
	}
	return nil
}
func (g repo) blobs(ctx context.Context, sha string, objects []object, prefix string, lfs bool) ([]File, error) {
	var request strings.Builder
	for _, o := range objects {
		request.WriteString(o.sha + "\n")
	}
	raw, err := g.command(ctx, request.String(), MaxContent+1<<20, "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	reader := bufio.NewReader(bytes.NewReader(raw))
	files := make([]File, 0, len(objects))
	fetched := false
	total := 0
	for _, o := range objects {
		line, err := reader.ReadString('\n')
		if err != nil || line != fmt.Sprintf("%s blob %d\n", o.sha, o.size) {
			return nil, ErrSource
		}
		data := make([]byte, o.size)
		if _, err := io.ReadFull(reader, data); err != nil {
			return nil, ErrSource
		}
		if b, err := reader.ReadByte(); b != '\n' || err != nil {
			return nil, ErrSource
		}
		if lfs && bytes.HasPrefix(data, []byte("version https://git-lfs.github.com/spec/v1\n")) {
			parts := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
			if len(parts) != 3 || !strings.HasPrefix(parts[1], "oid sha256:") || !strings.HasPrefix(parts[2], "size ") {
				return nil, ErrSource
			}
			id := strings.TrimPrefix(parts[1], "oid sha256:")
			n, e := strconv.ParseInt(strings.TrimPrefix(parts[2], "size "), 10, 64)
			if _, err := hex.DecodeString(id); err != nil || len(id) != 64 || e != nil || n < 0 {
				return nil, ErrSource
			}
			if check := domain.SourceLimit(0, int64(total)+min(n, domain.MaxEstimate), true); check != nil {
				return nil, &CapacityError{*check}
			}
			if !fetched {
				if _, err := g.command(ctx, "", 1<<20, "lfs", "fetch", "origin", sha); err != nil {
					return nil, err
				}
				fetched = true
			}
			data, err = os.ReadFile(filepath.Join(g.root, "lfs", "objects", id[:2], id[2:4], id))
			if err != nil || int64(len(data)) != n || Digest(data) != id {
				return nil, ErrSource
			}
		}
		total += len(data)
		if check := domain.SourceLimit(0, int64(total), true); check != nil {
			return nil, &CapacityError{*check}
		}
		files = append(files, File{path.Join(prefix, o.name), o.mode, data})
	}
	return files, nil
}

func (r Registry) Export(ctx context.Context, space string, d api.RepoSpec, secret []byte) (Export, error) {
	var out Export
	origin, ok := r.Lookup(space, d.Origin)
	if !ok || (origin.Username == "") != (len(secret) == 0) || !domain.ValidSet(api.RepoSet{ProjectID: "project", Items: []api.RepoSpec{d}}) {
		return out, ErrSource
	}
	root, err := os.MkdirTemp("", "matrestra-git-")
	if err != nil {
		return out, ErrSource
	}
	defer os.RemoveAll(root)
	g := repo{root: root, origin: origin, secret: secret}
	sha, err := g.fetch(ctx, d.Kind, d.Ref)
	if err != nil {
		return out, err
	}
	files, links, err := g.tree(ctx, sha)
	if err != nil {
		return out, err
	}
	if err = g.modules(ctx, sha, links, d.Submodules, r, space); err != nil {
		return out, err
	}
	out.Files, err = g.blobs(ctx, sha, files, d.Directory, d.LFS)
	if err != nil {
		return Export{}, err
	}
	out.Pins = []api.RepoPin{{Alias: d.Alias, Origin: d.Origin, Directory: d.Directory, Ref: d.Ref, Commit: sha, CredentialVersion: d.Version}}
	for _, m := range d.Submodules {
		sub, err := r.Export(ctx, space, api.RepoSpec{Alias: d.Alias, Directory: path.Join(d.Directory, m.Path), Origin: m.Origin, Kind: "sha", Ref: links[m.Path], LFS: d.LFS}, nil)
		if err != nil {
			return Export{}, err
		}
		sub.Pins[0].Alias = d.Alias + "/" + m.Path
		out.Pins = append(out.Pins, sub.Pins...)
		out.Files = append(out.Files, sub.Files...)
	}
	return out, nil
}

// Keep counting beyond the storage budget to include tar padding and the
// closing blocks in the diagnostic without retaining an oversized archive.
type archiveBuffer struct {
	data bytes.Buffer
	size int64
}

func (b *archiveBuffer) Write(p []byte) (int, error) {
	b.size += int64(len(p))
	if b.size > MaxContent {
		return len(p), nil
	}
	return b.data.Write(p)
}

// Archive emits a deterministic, regular-file-only workspace.
func Archive(files []File) ([]byte, error) {
	if check := domain.SourceLimit(len(files), 0, false); check != nil {
		return nil, &CapacityError{*check}
	}
	var data archiveBuffer
	tw := tar.NewWriter(&data)
	slices.SortFunc(files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	names := map[string]bool{}
	for _, v := range files {
		id := strings.ToLower(v.Path)
		if names[id] || !domain.Relative(v.Path) || v.Mode != 0644 && v.Mode != 0755 {
			return nil, ErrSource
		}
		names[id] = true
		if err := tw.WriteHeader(&tar.Header{Name: v.Path, Typeflag: tar.TypeReg, Mode: v.Mode, Size: int64(len(v.Data))}); err != nil {
			return nil, ErrSource
		}
		if _, err := tw.Write(v.Data); err != nil {
			return nil, ErrSource
		}
	}
	if err := tw.Close(); err != nil {
		return nil, ErrSource
	}
	if check := domain.SourceLimit(len(files), data.size, false); check != nil {
		return nil, &CapacityError{*check}
	}
	return data.data.Bytes(), nil
}
