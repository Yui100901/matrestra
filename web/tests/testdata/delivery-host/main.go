// This disposable Linux fixture serves one local Git repository and the
// platform's exact delivery bootstrap over separate loopback SSH listeners.
// It never evaluates a command, hostname or path supplied by the SSH peer.
package main

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/delivery/testdata/sshgit"
	"github.com/Yui100901/matrestra/internal/platform/remote"
	"golang.org/x/crypto/ssh"
)

func run(ctx context.Context, conn net.Conn, cfg *ssh.ServerConfig, home string, calls *atomic.Int32) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(90 * time.Second))
	server, offers, requests, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		return
	}
	defer server.Close()
	go ssh.DiscardRequests(requests)
	channel, ok := <-offers
	if !ok || channel.ChannelType() != "session" {
		return
	}
	stream, reqs, err := channel.Accept()
	if err != nil {
		return
	}
	defer stream.Close()
	req, ok := <-reqs
	var arg struct{ Command string }
	if !ok || req.Type != "exec" || ssh.Unmarshal(req.Payload, &arg) != nil || arg.Command != remote.Bootstrap() {
		return
	}
	if err := req.Reply(true, nil); err != nil {
		return
	}
	calls.Add(1)
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", remote.Bootstrap())
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin", "TMPDIR=" + home}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stream, stream, stream.Stderr()
	status := uint32(0)
	if cmd.Run() != nil {
		status = 1
	}
	_ = stream.CloseWrite()
	_, _ = stream.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
}

func main() {
	root, err := os.Getwd()
	if err != nil || runtime.GOOS != "linux" || os.Geteuid() <= 0 || filepath.Dir(root) != "/tmp" ||
		!strings.HasPrefix(filepath.Base(root), "matrestra-same-") {
		panic("requires a private non-root Linux fixture")
	}
	stat, err := os.Lstat(root)
	if err != nil || !stat.IsDir() || stat.Mode().Perm() != 0700 {
		panic("fixture directory is not private")
	}
	home := filepath.Join(root, "home")
	if err := os.Mkdir(home, 0700); err != nil {
		panic(err)
	}
	git, err := sshgit.Start(filepath.Join(root, "repo"))
	if err != nil {
		panic(err)
	}
	defer git.Close()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	key, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		panic(err)
	}
	password := rand.Text()
	cfg := &ssh.ServerConfig{PasswordCallback: func(m ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		if m.User() != "ci" || subtle.ConstantTimeCompare(p, []byte(password)) != 1 {
			return nil, errors.New("denied")
		}
		return nil, nil
	}}
	cfg.AddHostKey(key)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	var calls atomic.Int32
	var tasks sync.WaitGroup
	ctx, cancel := context.WithCancel(context.Background())
	tasks.Go(func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			tasks.Go(func() { run(ctx, conn, cfg, home, &calls) })
		}
	})
	defer func() {
		cancel()
		_ = listener.Close()
		tasks.Wait()
	}()
	// Only the parent process receives the one-use credentials on its pipe.
	out := json.NewEncoder(os.Stdout)
	if err := out.Encode(map[string]any{
		"port": listener.Addr().(*net.TCPAddr).Port, "password": password, "pin": ssh.FingerprintSHA256(key.PublicKey()),
		"git": map[string]string{"url": git.URL, "pin": git.Fingerprint, "key": string(git.Key)},
	}); err != nil {
		return
	}
	input := bufio.NewScanner(os.Stdin)
	for input.Scan() {
		if input.Text() != "state" {
			fmt.Fprintln(os.Stderr, "unexpected fixture request")
			return
		}
		if out.Encode(map[string]int32{"sessions": calls.Load(), "fetches": git.Requests.Load()}) != nil {
			return
		}
	}
}
