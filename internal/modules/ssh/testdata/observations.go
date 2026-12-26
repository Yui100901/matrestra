// Standalone loopback fixture for web/tests/ssh.mjs. The first connection
// closes immediately, the next two present different public host keys.
// No account can authenticate, and the process never handles a channel.
package main

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"time"

	"golang.org/x/crypto/ssh"
)

func host() ssh.Signer {
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		panic(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		panic(err)
	}
	return signer
}

func main() {
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		panic(err)
	}
	defer listener.Close()
	// Exit even if a browser run is interrupted before the probes complete.
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		_ = listener.Close()
	}()
	if err := listener.SetDeadline(time.Now().Add(2 * time.Minute)); err != nil {
		panic(err)
	}
	first, second := host(), host()
	if err := json.NewEncoder(os.Stdout).Encode(map[string]any{
		"port":  listener.Addr().(*net.TCPAddr).Port,
		"first": ssh.FingerprintSHA256(first.PublicKey()), "second": ssh.FingerprintSHA256(second.PublicKey()),
	}); err != nil {
		panic(err)
	}
	for _, key := range []ssh.Signer{nil, first, second} {
		c, err := listener.Accept()
		if err != nil {
			return
		}
		if key != nil {
			cfg := &ssh.ServerConfig{PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
				return nil, errors.New("login disabled")
			}}
			cfg.AddHostKey(key)
			if err := c.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
				panic(err)
			}
			_, _, _, _ = ssh.NewServerConn(c, cfg)
		}
		_ = c.Close()
	}
}
