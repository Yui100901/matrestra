// Package acceptance runs only on an explicitly selected disposable Linux
// engine. It never follows the caller's Docker context or remote environment.
package acceptance

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"

	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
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

func connect(t *testing.T) *engine.Client {
	t.Helper()
	requireLab(t)
	sshClient := sshSocket(t)
	host := engine.Identity{ID: docker(t, "info", "--format", "{{.ID}}"), Platform: "linux/" + runtime.GOARCH}
	client, err := engine.Open(t.Context(), socket, sshClient.DialContext, host, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	t.Log("Docker", docker(t, "version", "--format", "{{.Server.Version}}"), host.Platform, "via restricted SSH")
	return client
}

func build(t *testing.T, c *engine.Client, data []byte, sha string) string {
	t.Helper()
	before := strings.Fields(docker(t, "image", "ls", "--all", "--no-trunc", "--quiet"))
	id, err := c.Build(t.Context(), data, sha, c.Identity().Platform)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(before, id) {
		t.Cleanup(func() {
			images := strings.Fields(docker(t, "image", "ls", "--all", "--no-trunc", "--quiet"))
			if slices.Contains(images, id) {
				docker(t, "image", "rm", id)
			}
		})
	}
	return id
}

func name() string { return "matrestra-" + strings.ToLower(rand.Text()) }
