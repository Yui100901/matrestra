// Package gitstore exports reviewed Git trees. It never executes code from
// the repository, uses the ambient Git identity or recursively follows URLs.
package gitstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
)

const MaxContent = domain.MaxSourceBytes

var ErrSource = errors.New("repository unavailable or not admitted")

type Origin struct {
	URL        string `json:"url"`
	Repository string `json:"repository"`
	Space      string `json:"space"`
	Username   string `json:"username"`
	ID         int64  `json:"id"`
}
type Registry map[string]Origin

func Parse(raw string) (Registry, error) {
	sources := Registry{}
	if raw == "" {
		return sources, nil
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if !json.Valid([]byte(raw)) || decoder.Decode(&sources) != nil || len(sources) > 128 {
		return nil, ErrSource
	}
	for key, s := range sources {
		u, err := url.Parse(s.URL)
		if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path == "" || strings.ContainsAny(s.URL+s.Username, "\x00\t\r\n") || strings.Contains(s.Username, ":") || !domain.Alias(key) || !domain.Relative(s.Repository) || strings.Count(s.Repository, "/") != 1 || s.ID < 0 {
			return nil, ErrSource
		}
		switch u.Scheme {
		case "file":
			if u.Host != "" || s.Username != "" || !strings.HasPrefix(u.Path, "/") {
				return nil, ErrSource
			}
		case "https":
			if u.Hostname() == "" || !strings.HasSuffix(strings.TrimSuffix(u.Path, ".git"), "/"+s.Repository) {
				return nil, ErrSource
			}
		default:
			return nil, ErrSource
		}
	}
	return sources, nil
}
func (r Registry) Lookup(space, name string) (Origin, bool) {
	v, ok := r[name]
	return v, ok && (v.Space == "" || v.Space == space)
}
func (r Registry) Options(space string) []api.RepoOrigin {
	out := []api.RepoOrigin{}
	for k := range r {
		if v, ok := r.Lookup(space, k); ok {
			out = append(out, api.RepoOrigin{Name: k, Repository: v.Repository, Private: v.Username != ""})
		}
	}
	slices.SortFunc(out, func(a, b api.RepoOrigin) int { return strings.Compare(a.Name, b.Name) })
	return out
}
func Digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
func (r Registry) Version(space string, d api.RepoSet) (string, error) {
	selected := Registry{}
	for _, v := range d.Items {
		origin, ok := r.Lookup(space, v.Origin)
		if !ok || (origin.Username == "") != (v.CredentialID == "") {
			return "", ErrSource
		}
		selected[v.Origin] = origin
		for _, m := range v.Submodules {
			sub, ok := r.Lookup(space, m.Origin)
			if !ok || sub.Username != "" {
				return "", ErrSource
			}
			selected[m.Origin] = sub
		}
	}
	raw, err := json.Marshal(selected)
	return Digest(raw), err
}

type buffer struct {
	b        bytes.Buffer
	limit    int
	overflow bool
}

func (b *buffer) Write(data []byte) (int, error) {
	if len(data) > b.limit-b.b.Len() {
		b.overflow = true
		return 0, ErrSource
	}
	return b.b.Write(data)
}

type repo struct {
	root   string
	origin Origin
	secret []byte
}

func (g repo) command(ctx context.Context, input string, limit int, args ...string) ([]byte, error) {
	bounded, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(bounded, "git", args...)
	cmd.Dir = g.root
	cmd.WaitDelay = 2 * time.Second
	protocol := "https"
	if strings.HasPrefix(g.origin.URL, "file:") {
		protocol = "file"
	}
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + g.root, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=" + protocol, "GIT_LFS_SKIP_SMUDGE=1", "GIT_CONFIG_KEY_0=http.followRedirects", "GIT_CONFIG_VALUE_0=false", "GIT_CONFIG_KEY_1=credential.helper", "GIT_CONFIG_VALUE_1=", "GIT_CONFIG_KEY_2=core.hooksPath", "GIT_CONFIG_VALUE_2=" + filepath.Join(g.root, "no-hooks"), "LC_ALL=C"}
	if runtime.GOOS == "windows" {
		cmd.Env = append(cmd.Env, "SystemRoot="+os.Getenv("SystemRoot"), "TEMP="+g.root, "TMP="+g.root)
	}
	if len(g.secret) > 0 {
		cmd.Env = append(cmd.Env, "GIT_CONFIG_COUNT=4")
		value := base64.StdEncoding.EncodeToString(append([]byte(g.origin.Username+":"), g.secret...))
		cmd.Env = append(cmd.Env, "GIT_CONFIG_KEY_3=http."+g.origin.URL+".extraHeader", "GIT_CONFIG_VALUE_3=Authorization: Basic "+value)
	} else {
		cmd.Env = append(cmd.Env, "GIT_CONFIG_COUNT=3")
	}
	cmd.Stdin = strings.NewReader(input)
	out := buffer{limit: limit}
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		// A very large tree can fill the bounded listing buffer. Allow only
		// complete records to explain the failure, never to admit the tree.
		if out.overflow && args[0] == "ls-tree" {
			raw := out.b.Bytes()
			return raw[:bytes.LastIndexByte(raw, 0)+1], ErrSource
		}
		return nil, ErrSource
	}
	return out.b.Bytes(), nil
}
func (g repo) fetch(ctx context.Context, kind, ref string) (string, error) {
	if !domain.ValidRef(kind, ref) {
		return "", ErrSource
	}
	if _, err := g.command(ctx, "", 4096, "init", "--bare", "--quiet", "--template=", "."); err != nil {
		return "", err
	}
	if _, err := g.command(ctx, "", 4096, "remote", "add", "origin", g.origin.URL); err != nil {
		return "", err
	}
	want := ref
	switch kind {
	case "branch":
		want = "refs/heads/" + ref
	case "tag":
		want = "refs/tags/" + ref
	}
	if _, err := g.command(ctx, "", 4096, "fetch", "--quiet", "--depth=1", "--no-tags", "--no-recurse-submodules", "origin", want); err != nil {
		return "", err
	}
	raw, err := g.command(ctx, "", 256, "rev-parse", "--verify", "FETCH_HEAD^{commit}")
	sha := strings.TrimSpace(string(raw))
	if err != nil || !domain.SHA(sha) || kind == "sha" && ref != sha {
		return "", ErrSource
	}
	return sha, nil
}
