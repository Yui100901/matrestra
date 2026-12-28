// Package gitstore exports reviewed Git trees. It never executes code from
// the repository, uses the ambient Git identity or recursively follows URLs.
package gitstore

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
)

var ErrSource = errors.New("repository unavailable or not admitted")

type Origin struct {
	Address     string        `json:"address,omitempty"`
	Policy      SSHPolicy     `json:"-"`
	URL         string        `json:"url"`
	Repository  string        `json:"repository"`
	Space       string        `json:"space"`
	Username    string        `json:"username"`
	ID          int64         `json:"id"`
	ProjectID   string        `json:"projectId,omitempty"`
	Algorithm   string        `json:"algorithm,omitempty"`
	Fingerprint string        `json:"fingerprint,omitempty"`
	Transport   *SSHTransport `json:"-"`
}
type Registry map[string]Origin

func Parse(raw string) (Registry, error) {
	sources := Registry{}
	if raw == "" {
		return sources, nil
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if !json.Valid([]byte(raw)) || decoder.Decode(&sources) != nil {
		return nil, ErrSource
	}
	for key, s := range sources {
		if s.Fingerprint != "" || s.Algorithm != "" || s.Address != "" || s.ProjectID != "" && s.Space == "" {
			return nil, ErrSource
		}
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
			out = append(out, api.RepoOrigin{Name: k, Repository: v.Repository, Private: v.Username != "", SSH: v.Fingerprint != "", ProjectID: v.ProjectID})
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
		if !ok || !origin.AdmittedAddress() || origin.ProjectID != "" && origin.ProjectID != d.ProjectID || origin.Fingerprint != "" && v.LFS || (origin.Username == "") != (v.CredentialID == "") {
			return "", ErrSource
		}
		selected[v.Origin] = origin
		for _, m := range v.Submodules {
			sub, ok := r.Lookup(space, m.Origin)
			if !ok || sub.Username != "" || sub.ProjectID != "" && sub.ProjectID != d.ProjectID {
				return "", ErrSource
			}
			selected[m.Origin] = sub
		}
	}
	raw, err := json.Marshal(selected)
	return Digest(raw), err
}

type buffer struct {
	b     bytes.Buffer
	limit int
}

func (b *buffer) Write(data []byte) (int, error) {
	if len(data) > b.limit-b.b.Len() {
		return 0, ErrSource
	}
	return b.b.Write(data)
}

type repo struct {
	relay      string
	root       string
	origin     Origin
	secret     []byte
	diagnostic *buffer
}

func (g repo) git(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", args...)
	if g.diagnostic != nil {
		cmd.Stderr = g.diagnostic
	}
	cmd.Dir = g.root
	cmd.WaitDelay = 2 * time.Second
	protocol := "https"
	if strings.HasPrefix(g.origin.URL, "file:") {
		protocol = "file"
	} else if g.relay != "" {
		protocol = "git"
	} else if g.origin.Fingerprint != "" {
		protocol = ""
	}
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + g.root, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=" + protocol, "GIT_LFS_SKIP_SMUDGE=1", "GIT_CONFIG_KEY_0=http.followRedirects", "GIT_CONFIG_VALUE_0=false", "GIT_CONFIG_KEY_1=credential.helper", "GIT_CONFIG_VALUE_1=", "GIT_CONFIG_KEY_2=core.hooksPath", "GIT_CONFIG_VALUE_2=" + filepath.Join(g.root, "no-hooks"), "LC_ALL=C"}
	if runtime.GOOS == "windows" {
		cmd.Env = append(cmd.Env, "SystemRoot="+os.Getenv("SystemRoot"), "TEMP="+g.root, "TMP="+g.root)
	}
	if g.relay != "" {
		cmd.Env = append(cmd.Env, "GIT_CONFIG_COUNT=5", "GIT_CONFIG_KEY_3=remote.origin.url", "GIT_CONFIG_VALUE_3="+g.relay, "GIT_CONFIG_KEY_4=protocol.version", "GIT_CONFIG_VALUE_4=0")
	} else if len(g.secret) > 0 && protocol == "https" && len(args) > 0 && (args[0] == "fetch" || args[0] == "ls-remote" || args[0] == "lfs") {
		cmd.Env = append(cmd.Env, "GIT_CONFIG_COUNT=4")
		value := base64.StdEncoding.EncodeToString(append([]byte(g.origin.Username+":"), g.secret...))
		cmd.Env = append(cmd.Env, "GIT_CONFIG_KEY_3=http."+g.origin.URL+".extraHeader", "GIT_CONFIG_VALUE_3=Authorization: Basic "+value)
	} else {
		cmd.Env = append(cmd.Env, "GIT_CONFIG_COUNT=3")
	}
	return cmd
}

// Only tiny control responses (such as rev-parse) use a bounded buffer.
// The tree, object data and LFS output never pass through it.
func (g repo) command(ctx context.Context, input string, limit int, args ...string) ([]byte, error) {
	cmd := g.git(ctx, args...)
	if cmd.Err != nil {
		return nil, ErrGitClient
	}
	cmd.Stdin = strings.NewReader(input)
	out := buffer{limit: limit}
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, ErrSource
	}
	return out.b.Bytes(), nil
}

func (g repo) stream(ctx context.Context, in io.Reader, read func(*bufio.Reader) error, args ...string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := g.git(ctx, args...)
	cmd.Stdin = in
	pipe, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return ErrSource
	}
	r := bufio.NewReaderSize(pipe, 64<<10)
	err = read(r)
	if err == nil {
		if _, end := r.ReadByte(); end != io.EOF {
			err = ErrSource
		}
	}
	if err != nil {
		cancel()
		_ = pipe.Close()
	}
	if wait := cmd.Wait(); err == nil && wait != nil {
		err = ErrSource
	}
	return err
}

func (g repo) fetch(ctx context.Context, kind, ref string) (string, error) {
	return g.fetchDepth(ctx, kind, ref, 1)
}

func (g repo) fetchDepth(ctx context.Context, kind, ref string, depth int) (string, error) {
	if !domain.ValidRef(kind, ref) {
		return "", ErrSource
	}
	if _, err := g.command(ctx, "", 4096, "init", "--bare", "--quiet", "--template=", "."); err != nil {
		return "", err
	}
	if g.origin.Fingerprint == "" {
		if _, err := g.command(ctx, "", 4096, "remote", "add", "origin", g.origin.URL); err != nil {
			return "", err
		}
	}
	want := ref
	switch kind {
	case "branch":
		want = "refs/heads/" + ref
	case "tag":
		want = "refs/tags/" + ref
	}
	if err := g.remote(ctx, func(ctx context.Context, remote repo, _ string) error {
		if err := remote.git(ctx, "fetch", "--quiet", "--depth="+strconv.Itoa(depth), "--no-tags", "--no-recurse-submodules", "origin", want).Run(); err != nil {
			return ErrSource
		}
		return nil
	}); err != nil {
		return "", err
	}
	raw, err := g.command(ctx, "", 256, "rev-parse", "--verify", "FETCH_HEAD^{commit}")
	sha := strings.TrimSpace(string(raw))
	if err != nil || !domain.SHA(sha) || kind == "sha" && ref != sha {
		return "", ErrSource
	}
	return sha, nil
}
