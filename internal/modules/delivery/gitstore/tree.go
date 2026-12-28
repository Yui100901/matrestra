package gitstore

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
)

type object struct {
	name, sha  string
	size, mode int64
}

// Git emits NUL-delimited records. EOF inside a record is a failure, even
// if the records received so far form a complete, valid-looking tree.
func (g repo) records(ctx context.Context, accept func(string) error, args ...string) error {
	return g.stream(ctx, nil, func(r *bufio.Reader) error {
		for {
			row, err := r.ReadString(0)
			if err == io.EOF && row == "" {
				return nil
			}
			if err != nil || len(row) <= 1 {
				return ErrTree
			}
			if err := accept(row[:len(row)-1]); err != nil {
				return err
			}
		}
	}, args...)
}

func (g repo) tree(ctx context.Context, sha string) ([]object, map[string]string, error) {
	var files []object
	links := map[string]string{}
	err := g.records(ctx, func(line string) error {
		fields, name, ok := strings.Cut(line, "\t")
		cols := strings.Fields(fields)
		if !ok || !domain.Relative(name) || len(cols) != 4 || !domain.SHA(cols[2]) {
			return ErrTree
		}
		if cols[0] == "160000" && cols[1] == "commit" {
			if links[name] != "" {
				return ErrTree
			}
			links[name] = cols[2]
			return nil
		}
		if (cols[0] != "100644" && cols[0] != "100755") || cols[1] != "blob" {
			return ErrTree
		}
		size, err := strconv.ParseInt(cols[3], 10, 64)
		if err != nil || size < 0 {
			return ErrTree
		}
		mode := int64(0644)
		if cols[0] == "100755" {
			mode = 0755
		}
		files = append(files, object{name, cols[2], size, mode})
		return nil
	}, "ls-tree", "-rzl", sha)
	return files, links, err
}

func (g repo) modules(ctx context.Context, sha string, links map[string]string, allowed []api.RepoModule, origins Registry, space string) error {
	if len(allowed) != len(links) {
		return ErrTree
	}
	if len(links) == 0 {
		return nil
	}
	values := map[string]string{}
	err := g.records(ctx, func(row string) error {
		k, v, ok := strings.Cut(row, "\n")
		if !ok || v == "" || values[k] != "" {
			return ErrTree
		}
		values[k] = v
		return nil
	}, "config", "--null", "--blob", sha+":.gitmodules", "--get-regexp", "^submodule\\..*\\.(path|url)$")
	if err != nil || len(values) != 2*len(links) {
		return ErrTree
	}
	targets := make(map[string]string, len(links))
	for k, p := range values {
		if prefix, ok := strings.CutSuffix(k, ".path"); ok {
			url := values[prefix+".url"]
			if url == "" || targets[p] != "" {
				return ErrTree
			}
			targets[p] = url
		}
	}
	for _, m := range allowed {
		o, ok := origins.Lookup(space, m.Origin)
		if !ok || o.Username != "" || links[m.Path] == "" || targets[m.Path] != o.URL {
			return ErrTree
		}
		delete(targets, m.Path)
	}
	return nil
}

const prefixLFS = "version https://git-lfs.github.com/spec/v1\n"

// A v1 pointer has exactly three fields. Bound the pointer syntax, never
// the size of the object to which it refers.
func (g repo) expand(ctx context.Context, sha, name string, o object, r *bufio.Reader, w *Workspace, fetched *bool) error {
	if o.size > int64(len(prefixLFS+"oid sha256:")+64+len("\nsize ")+19+1) {
		return ErrObject
	}
	pointer := make([]byte, o.size)
	if _, err := io.ReadFull(r, pointer); err != nil {
		return ErrObject
	}
	parts := strings.Split(strings.TrimSuffix(string(pointer), "\n"), "\n")
	if len(parts) != 3 || !strings.HasPrefix(parts[1], "oid sha256:") || !strings.HasPrefix(parts[2], "size ") {
		return ErrObject
	}
	id := strings.TrimPrefix(parts[1], "oid sha256:")
	n, e := strconv.ParseInt(strings.TrimPrefix(parts[2], "size "), 10, 64)
	if _, err := hex.DecodeString(id); err != nil || len(id) != 64 || e != nil || n < 0 {
		return ErrObject
	}
	if !*fetched {
		if err := g.git(ctx, "lfs", "fetch", "origin", sha).Run(); err != nil {
			return ErrObject
		}
		*fetched = true
	}
	f, err := os.Open(filepath.Join(g.root, "lfs", "objects", id[:2], id[2:4], id))
	if err != nil {
		return ErrObject
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != n {
		return ErrObject
	}
	h := sha256.New()
	if err := w.add(name, o.mode, n, io.TeeReader(f, h)); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != id {
		return ErrObject
	}
	return nil
}

func (g repo) blobs(ctx context.Context, sha string, objects []object, prefix string, lfs bool, w *Workspace) error {
	var request strings.Builder
	for _, o := range objects {
		request.WriteString(o.sha)
		request.WriteByte('\n')
	}
	fetched := false
	return g.stream(ctx, strings.NewReader(request.String()), func(r *bufio.Reader) error {
		for _, o := range objects {
			line, err := r.ReadString('\n')
			if err != nil || line != fmt.Sprintf("%s blob %d\n", o.sha, o.size) {
				return ErrObject
			}
			name := path.Join(prefix, o.name)
			var head []byte
			if lfs && o.size >= int64(len(prefixLFS)) {
				head, err = r.Peek(len(prefixLFS))
				if err != nil {
					return ErrObject
				}
			}
			if bytes.Equal(head, []byte(prefixLFS)) {
				err = g.expand(ctx, sha, name, o, r, w, &fetched)
			} else {
				err = w.add(name, o.mode, o.size, r)
			}
			if err != nil {
				return err
			}
			if b, err := r.ReadByte(); b != '\n' || err != nil {
				return ErrObject
			}
		}
		return nil
	}, "cat-file", "--batch")
}

func (r Registry) Export(ctx context.Context, space string, d api.RepoSpec, secret []byte, w *Workspace) ([]api.RepoPin, error) {
	return r.export(ctx, space, d, secret, w, "")
}

// ExportTag accepts only the commit currently selected by this concrete
// remote tag. Checking FETCH_HEAD in this private repository also supports
// annotated tags without an extra, race-prone ls-remote request.
func (r Registry) ExportTag(ctx context.Context, space string, d api.RepoSpec, secret []byte, w *Workspace, after string) ([]api.RepoPin, error) {
	if d.Kind != "tag" || !domain.SHA(after) {
		return nil, ErrSource
	}
	return r.export(ctx, space, d, secret, w, after)
}

func (r Registry) export(ctx context.Context, space string, d api.RepoSpec, secret []byte, w *Workspace, after string) ([]api.RepoPin, error) {
	origin, ok := r.Lookup(space, d.Origin)
	if !ok || origin.Fingerprint != "" && d.LFS || (origin.Username == "") != (len(secret) == 0) || !domain.ValidSet(api.RepoSet{ProjectID: "project", Items: []api.RepoSpec{d}}) {
		return nil, ErrSource
	}
	root, err := os.MkdirTemp("", "matrestra-git-")
	if err != nil {
		return nil, ErrScratch
	}
	defer os.RemoveAll(root)
	g := repo{root: root, origin: origin, secret: secret}
	sha, err := g.fetch(ctx, d.Kind, d.Ref)
	if err != nil {
		return nil, err
	}
	if after != "" && after != sha {
		raw, err := g.command(ctx, "", 256, "rev-parse", "--verify", "FETCH_HEAD")
		if err != nil || strings.TrimSpace(string(raw)) != after {
			return nil, ErrSource
		}
	}
	files, links, err := g.tree(ctx, sha)
	if err != nil || g.modules(ctx, sha, links, d.Submodules, r, space) != nil {
		return nil, ErrTree
	}
	if err = g.blobs(ctx, sha, files, d.Directory, d.LFS, w); err != nil {
		if errors.Is(err, ErrSource) {
			return nil, ErrObject
		}
		return nil, err
	}
	pins := []api.RepoPin{{Alias: d.Alias, Kind: d.Kind, Origin: d.Origin, Directory: d.Directory, Ref: d.Ref, Commit: sha, CredentialVersion: d.Version}}
	for _, m := range d.Submodules {
		sub, err := r.Export(ctx, space, api.RepoSpec{Alias: d.Alias, Directory: path.Join(d.Directory, m.Path), Origin: m.Origin, Kind: "sha", Ref: links[m.Path], LFS: d.LFS}, nil, w)
		if err != nil {
			return nil, err
		}
		sub[0].Alias = d.Alias + "/" + m.Path
		pins = append(pins, sub...)
	}
	return pins, nil
}
