package runner

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// One authenticated, one-shot SSH channel, bound to loopback, for exactly
// the embedded program. Never pass the peer's command line to the shell.
func linuxRunner(t *testing.T, helper string) *ssh.Client {
	t.Helper()
	if runtime.GOOS != "linux" || os.Geteuid() == 0 {
		t.Skip("requires non-root Linux")
	}
	key := func() ssh.Signer {
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		k, err := ssh.NewSignerFromKey(priv)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	host, user := key(), key()
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if !bytes.Equal(k.Marshal(), user.PublicKey().Marshal()) {
			return nil, errors.New("unexpected identity")
		}
		return nil, nil
	}}
	cfg.AddHostKey(host)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	done := make(chan struct{})
	go func() {
		defer close(done)
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(2 * time.Minute))
		conn, channels, global, err := ssh.NewServerConn(c, cfg)
		if err != nil {
			return
		}
		defer conn.Close()
		defer conn.Wait()
		go ssh.DiscardRequests(global)
		offer, ok := <-channels
		if !ok || offer.ChannelType() != "session" {
			return
		}
		ch, reqs, err := offer.Accept()
		if err != nil {
			return
		}
		defer ch.Close()
		req, ok := <-reqs
		var arg struct{ Command string }
		if !ok || req.Type != "exec" || ssh.Unmarshal(req.Payload, &arg) != nil ||
			arg.Command != "python3 -I -c '"+strings.ReplaceAll(helper, "'", "'\"'\"'")+"'" {
			return
		}
		if req.Reply(true, nil) != nil {
			return
		}
		cmd := exec.CommandContext(t.Context(), "python3", "-I", "-c", helper)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = ch, ch, ch.Stderr()
		status := uint32(0)
		if err := cmd.Run(); err != nil {
			status = 1
		}
		_ = ch.CloseWrite()
		_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
	}()
	client, err := ssh.Dial("tcp", l.Addr().String(), &ssh.ClientConfig{User: "fixture", Auth: []ssh.AuthMethod{ssh.PublicKeys(user)}, HostKeyCallback: ssh.FixedHostKey(host.PublicKey()), Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close(); <-done })
	return client
}
