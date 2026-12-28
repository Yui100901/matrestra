package gitstore

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"time"

	"golang.org/x/crypto/ssh"
)

// Keep the private key and the authenticated SSH transport in this process.
// Native Git sees only a single-use loopback Git endpoint in its isolated
// environment. It cannot choose the SSH address, command or repository path.
func (g repo) remote(ctx context.Context, run func(context.Context, repo, string) error) error {
	if g.origin.Fingerprint == "" {
		if bytes.ContainsAny(g.secret, "\x00\r\n") || bytes.Contains(g.secret, []byte("PRIVATE KEY-----")) {
			return ErrSSHAuth
		}
		return run(ctx, g, g.origin.URL)
	}
	tr := g.origin.Transport
	addr, err := ParseSSH(g.origin.URL)
	if err != nil || tr == nil || tr.Connect == nil || g.origin.Algorithm == "" || addr.User != g.origin.Username || addr.Repository != g.origin.Repository || len(g.secret) == 0 {
		return ErrSource
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	pin := SSHIdentity{Algorithm: g.origin.Algorithm, Fingerprint: g.origin.Fingerprint, Address: g.origin.Address}
	return tr.Connect(ctx, addr, pin, g.origin.Policy, g.secret, func(client *ssh.Client) error {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return ErrSource
		}
		defer ln.Close()
		stop := context.AfterFunc(ctx, func() { ln.Close() })
		defer stop()
		nonce := rand.Text()
		done := make(chan error, 1)
		go func() { done <- relayUpload(ctx, ln, client, addr.Path, nonce) }()
		local := g
		local.secret = nil
		local.relay = "git://" + ln.Addr().String() + "/" + nonce
		localErr := run(ctx, local, "origin")
		// Also unblock Accept when Git could not start at all.
		ln.Close()
		if localErr != nil {
			client.Close()
		}
		if remoteErr := <-done; remoteErr != nil || localErr != nil {
			return ErrSource
		}
		return nil
	})
}

func relayUpload(ctx context.Context, ln net.Listener, client *ssh.Client, path, nonce string) error {
	conn, err := ln.Accept()
	if err != nil {
		return ErrSource
	}
	ln.Close()
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	// The child uses protocol v0. Consume exactly its expected daemon greeting,
	// never relay a client-selected service, protocol extension or path.
	msg := "git-upload-pack /" + nonce + "\x00host=" + ln.Addr().String() + "\x00"
	want := fmt.Sprintf("%04x%s", len(msg)+4, msg)
	got := make([]byte, len(want))
	if err = conn.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return ErrSource
	}
	if _, err = io.ReadFull(conn, got); err != nil || string(got) != want {
		return ErrSource
	}
	if err = conn.SetReadDeadline(time.Time{}); err != nil {
		return ErrSource
	}
	session, err := client.NewSession()
	if err != nil {
		return ErrSource
	}
	defer session.Close()
	stdin, err := session.StdinPipe()
	if err != nil {
		return ErrSource
	}
	session.Stdout = conn
	session.Stderr = io.Discard
	// ParseSSH excludes quotes, whitespace, options and shell metacharacters.
	if err = session.Start("git-upload-pack '" + path + "'"); err != nil {
		return ErrSource
	}
	copied := make(chan struct{})
	go func() {
		_, _ = io.Copy(stdin, conn)
		stdin.Close()
		close(copied)
	}()
	err = session.Wait()
	conn.Close()
	<-copied
	if err != nil {
		return ErrSource
	}
	return nil
}
