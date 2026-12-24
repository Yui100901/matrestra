// Package acceptance runs only on an explicitly selected disposable Linux
// engine. It never follows the caller's Docker context or remote environment.
package acceptance

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/containers/registry"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/ssh"
)

const socket = "/var/run/docker.sock"

func docker(t *testing.T, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", append([]string{"--host=unix://" + socket}, args...)...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir()}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("docker %s: %v", args[0], err)
	}
	return strings.TrimSpace(string(out))
}

func run(t *testing.T, bin string, args ...string) {
	t.Helper()
	if err := exec.CommandContext(t.Context(), bin, args...).Run(); err != nil {
		t.Fatal(bin, err)
	}
}
func file(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
func write(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func requireLab(t *testing.T) {
	t.Helper()
	if os.Getenv("MATRESTRA_TEST_DOCKER") != "isolated" {
		t.Skip("requires isolated Docker engine and restricted SSH")
	}
	if runtime.GOOS != "linux" || os.Geteuid() == 0 {
		t.Fatal("use a dedicated non-root Linux account")
	}
}

func key(t *testing.T) ssh.Signer {
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

// An ephemeral, non-root SSH server accepts exactly one authenticated
// connection and only direct-streamlocal to the test socket. No session,
// command, TCP forwarding or arbitrary socket path is permitted.
func sshSocket(t *testing.T) *ssh.Client {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	host, client := key(t), key(t)
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if c.User() != "operator" || !bytes.Equal(k.Marshal(), client.PublicKey().Marshal()) {
			return nil, errors.New("invalid identity")
		}
		return &ssh.Permissions{}, nil
	}}
	cfg.AddHostKey(host)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(3 * time.Minute))
		server, channels, requests, err := ssh.NewServerConn(conn, cfg)
		if err != nil {
			return
		}
		defer server.Close()
		go ssh.DiscardRequests(requests)
		for ch := range channels {
			var msg struct {
				Path, Reserved string
				Port           uint32
			}
			if ch.ChannelType() != "direct-streamlocal@openssh.com" || ssh.Unmarshal(ch.ExtraData(), &msg) != nil || msg.Path != socket {
				_ = ch.Reject(ssh.Prohibited, "restricted")
				continue
			}
			go forward(ch)
		}
	}()
	c, err := ssh.Dial("tcp", ln.Addr().String(), &ssh.ClientConfig{User: "operator", Auth: []ssh.AuthMethod{ssh.PublicKeys(client)}, HostKeyCallback: ssh.FixedHostKey(host.PublicKey()), Timeout: 3 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	if _, err = c.NewSession(); err == nil {
		t.Fatal("interactive access")
	}
	if _, err = c.Dial("unix", "/other.sock"); err == nil {
		t.Fatal("unexpected socket")
	}
	return c
}

func forward(ch ssh.NewChannel) {
	dst, err := net.DialTimeout("unix", socket, time.Second)
	if err != nil {
		_ = ch.Reject(ssh.ConnectionFailed, "unavailable")
		return
	}
	defer dst.Close()
	src, req, err := ch.Accept()
	if err != nil {
		return
	}
	defer src.Close()
	go ssh.DiscardRequests(req)
	go func() { _, _ = io.Copy(dst, src); _ = dst.Close() }()
	_, _ = io.Copy(src, dst)
}

func name() string { return "matrestra-" + strings.ToLower(rand.Text()) }

const distribution = "registry:3@sha256:b16f50434f3fc0f545c4b340b166b0d80f229c027859729bff1407396d006586"

func private(t *testing.T, users []string, passwords [][]byte) registry.Server {
	dir := t.TempDir()
	run(t, "openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1", "-subj", "/CN=loopback",
		"-addext", "subjectAltName=IP:127.0.0.1", "-keyout", dir+"/tls.key", "-out", dir+"/tls.crt")
	var ht bytes.Buffer
	for i, u := range users {
		hash, err := bcrypt.GenerateFromPassword(passwords[i], bcrypt.MinCost)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&ht, "%s:%s\n", u, hash)
	}
	write(t, dir+"/htpasswd", ht.Bytes())
	ref := distribution
	if os.Getenv("MATRESTRA_TEST_REGISTRY_LOCAL") == "1" {
		ref = docker(t, "image", "inspect", "--format", "{{.Id}}", distribution)
	}
	id := docker(t, "create", "--name", name(), "--cap-drop=ALL", "--security-opt=no-new-privileges:true", "-p", "127.0.0.1::5000",
		"-e", "REGISTRY_HTTP_TLS_CERTIFICATE=/tls.crt", "-e", "REGISTRY_HTTP_TLS_KEY=/tls.key",
		"-e", "REGISTRY_AUTH=htpasswd", "-e", "REGISTRY_AUTH_HTPASSWD_REALM=lab", "-e", "REGISTRY_AUTH_HTPASSWD_PATH=/htpasswd", ref)
	t.Cleanup(func() { docker(t, "rm", "-f", "-v", id) })
	for _, f := range []string{"tls.key", "tls.crt", "htpasswd"} {
		// Rootless daemons may translate the copied file owner. The private
		// parent remains 0700, only this disposable fixture reads these files.
		if err := os.Chmod(dir+"/"+f, 0444); err != nil {
			t.Fatal(err)
		}
		docker(t, "cp", dir+"/"+f, id+":/"+f)
	}
	docker(t, "start", id)
	host := docker(t, "port", id, "5000/tcp")
	if !strings.HasPrefix(host, "127.0.0.1:") {
		t.Fatal("non-local registry")
	}
	return registry.Server{Host: host, Repository: "lab/image", CA: file(t, dir+"/tls.crt")}
}

// GraphFixture exposes only test inputs to the host acceptance test. No
// executable, registry key, credential or daemon comes from user settings.
type GraphFixture struct {
	Client               *ssh.Client
	Socket, Engine, Name string
	Server               registry.Server
	CAFile, Password     string
	Probe                []byte
	Images               []string
}

func Graph(t *testing.T) *GraphFixture {
	t.Helper()
	requireLab(t)
	if runtime.GOARCH != "amd64" {
		t.Skip("the host graph fixture uses a Linux amd64 artifact")
	}
	path := t.TempDir() + "/probe"
	cmd := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-ldflags=-s -w -buildid="+rand.Text(), "-o", path, "../modules/containers/acceptance/testdata/probe")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if err := cmd.Run(); err != nil {
		t.Fatal("compile isolated probe", err)
	}
	f := &GraphFixture{Client: sshSocket(t), Socket: socket, Engine: docker(t, "info", "--format", "{{.ID}}"), Name: name(), Password: rand.Text(), Probe: file(t, path)}
	f.Server = private(t, []string{"publisher"}, [][]byte{[]byte(f.Password)})
	f.Server.Username = "publisher"
	f.CAFile = t.TempDir() + "/trust.crt"
	write(t, f.CAFile, f.Server.CA)
	list := func() []string { return strings.Fields(docker(t, "image", "ls", "--all", "--no-trunc", "--quiet")) }
	before := list()
	t.Cleanup(func() {
		for _, id := range strings.Fields(docker(t, "ps", "-aq", "--no-trunc", "--filter", "name=^/"+f.Name+"$")) {
			docker(t, "rm", "-f", id)
		}
		for _, id := range f.Images {
			if !slices.Contains(before, id) && slices.Contains(list(), id) {
				docker(t, "image", "rm", id)
			}
		}
	})
	return f
}
