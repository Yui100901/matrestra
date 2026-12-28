package gitstore

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestSSHGitAddress(t *testing.T) {
	for _, test := range []struct{ url, address, path, user string }{
		{"git@git.example.test:team/app.git", "git.example.test:22", "team/app.git", "git"},
		{"ssh://git.example.test/dept/team/app.git", "git.example.test:22", "/dept/team/app.git", "git"},
		{"ssh://reader@[2001:db8::2]:2222/team/app", "[2001:db8::2]:2222", "/team/app", "reader"},
	} {
		addr, err := ParseSSH(test.url)
		if err != nil || addr.Address != test.address || addr.Path != test.path || addr.User != test.user || addr.Repository != "team/app" {
			t.Fatal("clone address", test.url, err)
		}
	}
	for _, raw := range []string{
		"git@host:team/app.git;extra", "git@host:team/a'b", "git@host:team/../abc", "git@host:team/-arg", "git@host:team/.git/config",
		"-option@host:team/app", "root@host:team/app", "administrator@host:team/app", "git@-host:team/app", "git@host:team/app\n",
		"git@host:/usr/local/dir", "git@host:team/app?token=ignored", "git@host:team/app#frag", "file:///team/app",
		"ssh://git:pass@host/team/app", "ssh://git@host:65536/team/app", "ssh://git@host:0/team/app", "ssh://git@host/team%2fapp",
		"ssh://host/team/$(id)", "ssh://git@host/team/name\\file", "ssh://git@host/~user/team/app",
	} {
		if _, err := ParseSSH(raw); !errors.Is(err, ErrSource) {
			t.Fatal("invalid SSH address accepted", raw)
		}
	}
}

func TestSSHGitChildIsolation(t *testing.T) {
	key := []byte("-----BEGIN OPENSSH PRIVATE KEY-----\nfixture\n-----END OPENSSH PRIVATE KEY-----\n")
	g := repo{root: t.TempDir(), origin: Origin{Username: "git", URL: "git@host:team/app.git", Fingerprint: "test"}, secret: key}
	t.Setenv("GIT_SSH_COMMAND", "untrusted")
	t.Setenv("SSH_AUTH_SOCK", "ambient")
	t.Setenv("GIT_TRACE", "trace")
	for _, relay := range []string{"", "git://127.0.0.1:10000/test"} {
		g.relay = relay
		for _, cmd := range []string{"init", "fetch", "ls-remote", "lfs", "rev-parse"} {
			c := g.git(t.Context(), cmd, "origin")
			output := strings.Join(append(c.Env, c.Args...), "\n")
			for _, bad := range []string{"PRIVATE KEY", "git@host", "GIT_SSH_COMMAND=", "SSH_AUTH_SOCK=", "GIT_TRACE=", "Authorization:", base64.StdEncoding.EncodeToString(append([]byte("git:"), key...))} {
				if strings.Contains(output, bad) {
					t.Fatalf("unexpected inheritance in %s", cmd)
				}
			}
		}
	}
	if entries, err := os.ReadDir(g.root); err != nil || len(entries) != 0 {
		t.Fatal("wrote SSH material to scratch", err)
	}
	g.origin = Origin{URL: "https://git.example.test/team/app", Username: "test"}
	if err := g.remote(context.Background(), func(context.Context, repo, string) error { t.Fatal("sent SSH key as HTTPS password"); return nil }); !errors.Is(err, ErrSSHAuth) {
		t.Fatal(err)
	}
}

func TestSSHGitScopeAndLFS(t *testing.T) {
	r := Registry{"main": {URL: "git@host:team/app.git", ProjectID: "p", Username: "git", Fingerprint: "abc", Address: "192.0.2.1", Transport: &SSHTransport{}}, "sub": {ProjectID: "other"}}
	spec := api.RepoSpec{Origin: "main", CredentialID: "credential"}
	if _, err := r.Version("space", api.RepoSet{ProjectID: "p", Items: []api.RepoSpec{spec}}); err != nil {
		t.Fatal("valid SSH grant", err)
	}
	if _, err := r.Version("space", api.RepoSet{ProjectID: "other", Items: []api.RepoSpec{spec}}); !errors.Is(err, ErrSource) {
		t.Fatal("different project", err)
	}
	spec.LFS = true
	if _, err := r.Version("space", api.RepoSet{ProjectID: "p", Items: []api.RepoSpec{spec}}); !errors.Is(err, ErrSource) {
		t.Fatal("implicit SSH LFS allowed", err)
	}
	spec.LFS = false
	spec.Submodules = []api.RepoModule{{Path: "sub", Origin: "sub"}}
	if _, err := r.Version("space", api.RepoSet{ProjectID: "p", Items: []api.RepoSpec{spec}}); !errors.Is(err, ErrSource) {
		t.Fatal("different project submodule", err)
	}
}
