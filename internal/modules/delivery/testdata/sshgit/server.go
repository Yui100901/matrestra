// Package sshgit serves only a single local fixture repository. Authentication
// keys are ephemeral. No shell, subsystem or client-supplied path is executed.
package sshgit

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
)

type Server struct {
	listener    net.Listener
	config      atomic.Pointer[ssh.ServerConfig]
	group       sync.WaitGroup
	dir         string
	public      ssh.PublicKey
	Fingerprint string
	URL         string
	Key         []byte
	Auth        atomic.Int32
	Requests    atomic.Int32
}

func Start(dir string) (*Server, error) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		return nil, err
	}
	block, err := ssh.MarshalPrivateKey(key, "fixture")
	if err != nil {
		return nil, err
	}
	s := &Server{dir: dir, public: signer.PublicKey(), Key: pem.EncodeToMemory(block)}
	if err = s.Rotate(); err != nil {
		return nil, err
	}
	s.listener, err = net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s.URL = "ssh://git@" + s.listener.Addr().String() + "/team/demo.git"
	s.group.Go(func() {
		for {
			conn, err := s.listener.Accept()
			if err != nil {
				return
			}
			s.group.Go(func() { s.serve(conn) })
		}
	})
	return s, nil
}

func (s *Server) Rotate() error {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		return err
	}
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		s.Auth.Add(1)
		if m.User() == "git" && bytes.Equal(k.Marshal(), s.public.Marshal()) {
			return nil, nil
		}
		return nil, errors.New("denied")
	}}
	cfg.AddHostKey(signer)
	s.Fingerprint = ssh.FingerprintSHA256(signer.PublicKey())
	s.config.Store(cfg)
	return nil
}

func (s *Server) Close() {
	s.listener.Close()
	s.group.Wait()
	clear(s.Key)
}

func (s *Server) serve(conn net.Conn) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(25 * time.Second))
	server, chans, requests, err := ssh.NewServerConn(conn, s.config.Load())
	if err != nil {
		return
	}
	defer server.Close()
	go ssh.DiscardRequests(requests)
	ch, ok := <-chans
	if !ok || ch.ChannelType() != "session" {
		return
	}
	stream, reqs, err := ch.Accept()
	if err != nil {
		return
	}
	defer stream.Close()
	req, ok := <-reqs
	var command struct{ Command string }
	if !ok || req.Type != "exec" || ssh.Unmarshal(req.Payload, &command) != nil || command.Command != "git-upload-pack '/team/demo.git'" {
		return
	}
	s.Requests.Add(1)
	req.Reply(true, nil)
	cmd := exec.Command("git", "upload-pack", ".")
	cmd.Dir = s.dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	cmd.Stdout = stream
	cmd.Stderr = io.Discard
	in, err := cmd.StdinPipe()
	if err != nil {
		return
	}
	if err = cmd.Start(); err != nil {
		return
	}
	go func() { _, _ = io.Copy(in, stream); in.Close() }()
	var status struct{ Code uint32 }
	if cmd.Wait() != nil {
		status.Code = 1
	}
	stream.SendRequest("exit-status", false, ssh.Marshal(&status))
}
