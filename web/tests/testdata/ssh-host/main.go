// Standalone loopback fixture for the browser suite. It never opens a
// shell, reads system files or contacts any other host.
package main

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net"
	"os"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
)

type fixture struct {
	config                     atomic.Pointer[ssh.ServerConfig]
	deny, stall                atomic.Bool
	attempts, channels, probes atomic.Int32
}

func (f *fixture) rotate(password string) string {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	key, err := ssh.NewSignerFromKey(private)
	if err != nil {
		panic(err)
	}
	config := &ssh.ServerConfig{PasswordCallback: func(m ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		f.attempts.Add(1)
		if !f.deny.Load() && m.User() == "fixture" && string(p) == password {
			return nil, nil
		}
		return nil, errors.New("denied")
	}}
	config.AddHostKey(key)
	f.config.Store(config)
	return ssh.FingerprintSHA256(key.PublicKey())
}

func (f *fixture) serve(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	if f.stall.Load() {
		_, _ = conn.Read(make([]byte, 2048))
		_, _ = conn.Read(make([]byte, 2048))
		return
	}
	server, channels, requests, err := ssh.NewServerConn(conn, f.config.Load())
	if err != nil {
		return
	}
	defer server.Close()
	go func() {
		for c := range channels {
			f.channels.Add(1)
			_ = c.Reject(ssh.Prohibited, "no channels")
		}
	}()
	for r := range requests {
		if r.Type == "keepalive@openssh.com" {
			f.probes.Add(1)
		}
		_ = r.Reply(false, nil)
	}
}

func main() {
	in := bufio.NewScanner(os.Stdin)
	if !in.Scan() || len(in.Text()) < 20 {
		return
	}
	password := in.Text()
	var f fixture
	pin := f.rotate(password)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go f.serve(conn)
		}
	}()
	out := json.NewEncoder(os.Stdout)
	for in.Scan() {
		switch in.Text() {
		case "rotate":
			pin = f.rotate(password)
		case "deny":
			f.deny.Store(true)
		case "stall":
			f.stall.Store(true)
		case "resume":
			f.deny.Store(false)
			f.stall.Store(false)
		case "state":
		default:
			return
		}
		if err := out.Encode(map[string]any{
			"port": listener.Addr().(*net.TCPAddr).Port, "pin": pin, "attempts": f.attempts.Load(),
			"channels": f.channels.Load(), "probes": f.probes.Load(),
		}); err != nil {
			return
		}
	}
}
