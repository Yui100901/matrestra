package gitstore

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

const browserPage = 50

// Only UI previews are clipped. The build checkout/export path is unchanged.
const previewBytes = 128 << 10

func ValidBrowse(q api.RepoBrowse) bool {
	if q.ProjectID == "" || q.Revision < 1 || !domain.Alias(q.Alias) ||
		q.Offset < 0 || q.Offset > 1000000 || q.Offset%browserPage != 0 ||
		q.RefType != "" && (q.Action != "refs" || q.RefType != "branch" && q.RefType != "tag") ||
		(q.Kind != "" || q.Ref != "") && !domain.ValidRef(q.Kind, q.Ref) ||
		q.Commit != "" && !domain.SHA(q.Commit) || len(q.Query) > 160 ||
		q.Path != "" && !domain.Relative(q.Path) {
		return false
	}
	switch q.Action {
	case "refs":
		return q.Path == "" && q.Commit == "" && q.Kind == ""
	case "commits":
		return q.Path == "" && q.Query == ""
	case "tree":
		return q.Query == ""
	case "file":
		return q.Path != "" && q.Query == "" && q.Offset == 0
	}
	return false
}

// Keep Git's diagnostics private. They can include URLs, paths or remote text.
func browserFailure(message string) string {
	message = strings.ToLower(message)
	for _, reason := range []string{"authentication failed", "could not read username", "authorization failed", "error: 403", "error: 401"} {
		if strings.Contains(message, reason) {
			return "authentication"
		}
	}
	for _, reason := range []string{"couldn't find remote ref", "not our ref", "unadvertised object"} {
		if strings.Contains(message, reason) {
			return "reference"
		}
	}
	return "connection"
}

func remoteFailure(err error, diagnostic *buffer) string {
	switch {
	case errors.Is(err, ErrGitClient):
		return "git_client"
	case errors.Is(err, ErrSSHIdentity):
		return "host_key"
	case errors.Is(err, ErrSSHAuth):
		return "authentication"
	default:
		return browserFailure(diagnostic.b.String())
	}
}

func (r Registry) Browse(ctx context.Context, space string, d api.RepoSpec, secret []byte, q api.RepoBrowse) (api.RepoBrowser, error) {
	if !ValidBrowse(q) || q.Alias != d.Alias {
		return api.RepoBrowser{}, ErrSource
	}
	return r.browse(ctx, space, d, secret, q)
}

func (r Registry) Connect(ctx context.Context, space string, secret []byte, in api.GitConnect) (api.RepoBrowser, error) {
	if !ValidConnect(in) {
		return api.RepoBrowser{}, ErrSource
	}
	q := api.RepoBrowse{ProjectID: in.ProjectID, Action: "refs", Query: in.Query, RefType: in.RefType, Offset: in.Offset}
	return r.browse(ctx, space, api.RepoSpec{Origin: in.Origin}, secret, q)
}

func ValidConnect(in api.GitConnect) bool {
	return in.ProjectID != "" && domain.Alias(in.Origin) && in.Version >= 0 && (in.CredentialID == "") == (in.Version == 0) &&
		in.Offset >= 0 && in.Offset <= 1000000 && in.Offset%browserPage == 0 && len(in.Query) <= 160 && (in.RefType == "" || in.RefType == "branch" || in.RefType == "tag")
}

func (r Registry) browse(ctx context.Context, space string, d api.RepoSpec, secret []byte, q api.RepoBrowse) (api.RepoBrowser, error) {
	out := api.RepoBrowser{Refs: []api.RepoBrowserRef{}, Entries: []api.RepoBrowserFile{}, Commits: []api.RepoCommit{}}
	origin, ok := r.Lookup(space, d.Origin)
	if !ok || origin.ProjectID != "" && origin.ProjectID != q.ProjectID || (origin.Username == "") != (len(secret) == 0) {
		return out, ErrSource
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	root, err := os.MkdirTemp("", "matrestra-browse-")
	if err != nil {
		return out, ErrScratch
	}
	defer os.RemoveAll(root)
	g := repo{root: root, origin: origin, secret: secret, diagnostic: &buffer{limit: 16 << 10}}
	if q.Action == "refs" {
		if err := g.refs(ctx, d, q, &out); err != nil {
			out.Refs, out.Commit, out.More, out.Failure = []api.RepoBrowserRef{}, "", false, remoteFailure(err, g.diagnostic)
			out.DefaultBranch, out.Branches, out.Tags = "", 0, 0
		}
		return out, nil
	}
	if q.Kind != "" {
		d.Kind, d.Ref = q.Kind, q.Ref
	}
	depth := 1
	if q.Action == "commits" {
		depth = q.Offset + browserPage + 1
	}
	sha, err := g.fetchDepth(ctx, d.Kind, d.Ref, depth)
	if err != nil {
		out.Failure = remoteFailure(err, g.diagnostic)
		return out, nil
	}
	if q.Commit != "" && q.Commit != sha {
		out.Failure = "changed"
		return out, nil
	}
	out.Commit = sha
	if q.Action == "commits" {
		err = g.commits(ctx, sha, q.Offset, &out)
	} else {
		err = g.browseTree(ctx, sha, q, &out)
	}
	if err != nil {
		out.Failure, out.Entries, out.Commits, out.More = "unavailable", []api.RepoBrowserFile{}, []api.RepoCommit{}, false
		out.Content = ""
	}
	return out, nil
}

func (g repo) refs(ctx context.Context, d api.RepoSpec, q api.RepoBrowse, out *api.RepoBrowser) error {
	// Sort by refname so the peeled SHA of an annotated tag follows its tag.
	// Page over logical refs, not the extra lines annotated tags generate.
	if _, err := g.command(ctx, "", 4096, "init", "--bare", "--quiet", "--template=", "."); err != nil {
		return err
	}
	offset := q.Offset
	query := strings.ToLower(q.Query)
	read := func(r *bufio.Reader) error {
		for {
			line, err := r.ReadSlice('\n')
			if err == io.EOF && len(line) == 0 {
				return nil
			}
			if err != nil {
				return ErrSource
			}
			sha, full, ok := strings.Cut(strings.TrimSpace(string(line)), "\t")
			if ok && full == "HEAD" {
				if ref, ok := strings.CutPrefix(sha, "ref: refs/heads/"); ok && domain.ValidRef("branch", ref) {
					out.DefaultBranch = ref
				}
				continue
			}
			if !ok || !domain.SHA(sha) {
				return ErrSource
			}
			if !strings.HasPrefix(full, "refs/heads/") && !strings.HasPrefix(full, "refs/tags/") {
				continue
			}
			kind, name := "branch", strings.TrimPrefix(full, "refs/heads/")
			if strings.HasPrefix(full, "refs/tags/") {
				kind, name = "tag", strings.TrimPrefix(full, "refs/tags/")
			}
			peeled := strings.HasSuffix(name, "^{}")
			name = strings.TrimSuffix(name, "^{}")
			if !domain.ValidRef(kind, name) {
				continue
			}
			if d.Kind == kind && d.Ref == name {
				out.Commit = sha
			}
			if !peeled {
				if kind == "branch" {
					out.Branches++
				} else {
					out.Tags++
				}
			}
			if q.RefType != "" && q.RefType != kind || !strings.Contains(strings.ToLower(name), query) {
				continue
			}
			if peeled {
				if n := len(out.Refs); n > 0 && out.Refs[n-1].Kind == kind && out.Refs[n-1].Name == name {
					out.Refs[n-1].Commit = sha
				}
				continue
			}
			if offset > 0 {
				offset--
				continue
			}
			if len(out.Refs) == browserPage {
				out.More = true
				continue
			}
			out.Refs = append(out.Refs, api.RepoBrowserRef{Kind: kind, Name: name, Commit: sha})
		}
	}
	err := g.remote(ctx, func(ctx context.Context, remote repo, origin string) error {
		return remote.stream(ctx, nil, read, "ls-remote", "--sort=refname", "--symref", "--", origin, "HEAD", "refs/heads/*", "refs/tags/*")
	})
	if err == nil && d.Kind != "" && d.Kind != "sha" && out.Commit == "" {
		out.Failure = "reference"
	}
	return err
}

func (g repo) commits(ctx context.Context, sha string, offset int, out *api.RepoBrowser) error {
	return g.records(ctx, func(row string) error {
		parts := strings.SplitN(row, "\t", 4)
		if len(parts) != 4 || !domain.SHA(parts[0]) {
			return ErrTree
		}
		t, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || t < 0 || t > 253402300799 {
			return ErrTree
		}
		if len(out.Commits) == browserPage {
			out.More = true
			return nil
		}
		out.Commits = append(out.Commits, api.RepoCommit{Commit: parts[0], At: t * 1000, Author: sanitize.Redact(parts[2]), Subject: sanitize.Redact(parts[3])})
		return nil
	}, "log", "--first-parent", "--no-show-signature", "--no-decorate", "-z", "--format=%H%x09%ct%x09%an%x09%s",
		"--skip="+strconv.Itoa(offset), "--max-count="+strconv.Itoa(browserPage+1), sha, "--")
}

func (g repo) browseTree(ctx context.Context, sha string, q api.RepoBrowse, out *api.RepoBrowser) error {
	dir, filename := q.Path, ""
	if q.Action == "file" {
		dir, filename = path.Dir(q.Path), path.Base(q.Path)
		if dir == "." {
			dir = ""
		}
	}
	tree := sha
	if dir != "" {
		tree += ":" + dir
	}
	offset := q.Offset
	var blob string
	var size int64
	err := g.records(ctx, func(row string) error {
		header, name, ok := strings.Cut(row, "\t")
		fields := strings.Fields(header)
		if !ok || len(fields) != 4 || !domain.SHA(fields[2]) {
			return ErrTree
		}
		if !domain.Relative(name) || strings.Contains(name, "/") {
			return nil
		}
		item := api.RepoBrowserFile{Name: name}
		switch fields[0] {
		case "040000":
			item.Kind = "directory"
		case "160000":
			item.Kind = "submodule"
		case "120000":
			item.Kind = "symlink"
		case "100644", "100755":
			s, err := strconv.ParseInt(fields[3], 10, 64)
			if err != nil || s < 0 || fields[1] != "blob" {
				return ErrTree
			}
			item.Kind, item.Size = "file", s
			if filename == name {
				blob, size = fields[2], s
			}
		default:
			return ErrTree
		}
		if filename != "" {
			return nil
		}
		if offset > 0 {
			offset--
			return nil
		}
		if len(out.Entries) == browserPage {
			out.More = true
			return nil
		}
		out.Entries = append(out.Entries, item)
		return nil
	}, "ls-tree", "-l", "-z", tree, "--")
	if err != nil || filename == "" {
		return err
	}
	if blob == "" {
		return ErrTree
	}
	return g.stream(ctx, nil, func(r *bufio.Reader) error {
		b, err := io.ReadAll(io.LimitReader(r, previewBytes))
		if err != nil || int64(len(b)) != min(size, int64(previewBytes)) {
			return ErrTree
		}
		rest, err := io.Copy(io.Discard, r)
		if err != nil || rest+int64(len(b)) != size {
			return ErrTree
		}
		out.Truncated = rest > 0
		if out.Truncated {
			for i := 0; i < utf8.UTFMax-1 && !utf8.Valid(b); i++ {
				b = b[:len(b)-1]
			}
		}
		out.Binary = bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b)
		if !out.Binary {
			lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
			for i := range lines {
				lines[i] = sanitize.Redact(lines[i])
			}
			out.Content = strings.Join(lines, "\n")
		}
		return nil
	}, "cat-file", "blob", blob)
}
