package transport

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestReadOnlyAndHostChange(t *testing.T) {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	var attempts, channels atomic.Int32
	cfg := &ssh.ServerConfig{PasswordCallback: func(m ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		attempts.Add(1)
		if m.User() == "operator" && string(p) == "demo" {
			return nil, nil
		}
		return nil, errors.New("denied")
	}}
	cfg.AddHostKey(key)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			wg.Go(func() {
				defer conn.Close()
				server, ch, req, err := ssh.NewServerConn(conn, cfg)
				if err != nil {
					return
				}
				defer server.Close()
				wg.Go(func() {
					for c := range ch {
						channels.Add(1)
						c.Reject(ssh.Prohibited, "no channels")
					}
				})
				for r := range req {
					r.Reply(false, nil)
				}
			})
		}
	})
	defer func() { l.Close(); wg.Wait() }()
	address := l.Addr().String()
	observed, err := Observe(t.Context(), address)
	if err != nil || observed.Fingerprint != ssh.FingerprintSHA256(key.PublicKey()) || attempts.Load() != 0 {
		t.Fatal(observed, err)
	}
	target := Target{Address: address, User: "operator", Method: "password"}
	if _, err := Probe(t.Context(), target, []byte("demo")); !errors.Is(err, ErrHost) {
		t.Fatal(err)
	}
	target.Trusted = Identity{Algorithm: observed.Algorithm, Fingerprint: "unrelated"}
	if v, err := Probe(t.Context(), target, []byte("demo")); v != observed || !errors.Is(err, ErrHost) || attempts.Load() != 0 {
		t.Fatal(v, err)
	}
	target.Trusted = observed
	if _, err := Probe(t.Context(), target, []byte("wrong")); !errors.Is(err, ErrAuth) {
		t.Fatal(err)
	}
	if _, err := Probe(t.Context(), target, []byte("demo")); err != nil || channels.Load() != 0 || attempts.Load() != 2 {
		t.Fatal(err, attempts.Load(), channels.Load())
	}
}

func TestCancelDuringHandshake(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := Observe(ctx, l.Addr().String()); done <- err }()
	c, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stalled connection")
	}
}

func TestOptInHost(t *testing.T) {
	addr := os.Getenv("MATRESTRA_TEST_SSH_ADDRESS")
	if addr == "" {
		t.Skip("no opt-in SSH host")
	}
	expected := os.Getenv("MATRESTRA_TEST_SSH_PIN")
	observed, err := Observe(t.Context(), addr)
	if err != nil || expected == "" || observed.Fingerprint != expected {
		t.Fatal("host did not match the independently supplied fingerprint")
	}
	target := Target{Address: addr, User: os.Getenv("MATRESTRA_TEST_SSH_USER"), Method: "password", Trusted: observed}
	if _, err := Probe(t.Context(), target, []byte(os.Getenv("MATRESTRA_TEST_SSH_PASSWORD"))); err != nil {
		t.Fatal(err)
	}
}
