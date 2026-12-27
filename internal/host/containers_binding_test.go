package host

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"

	"github.com/Yui100901/matrestra/api"
	control "github.com/Yui100901/matrestra/internal/modules/containers/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"golang.org/x/crypto/ssh"
)

// Exercise the actual SSH client dial path without contacting a host.
type dockerProbeConn struct {
	ssh.Conn
	engine string
}

type dockerProbeChannel struct{ net.Conn }

func (c dockerProbeChannel) CloseWrite() error   { return c.Close() }
func (dockerProbeChannel) Stderr() io.ReadWriter { return new(bytes.Buffer) }
func (dockerProbeChannel) SendRequest(string, bool, []byte) (bool, error) {
	return false, access.ErrDenied
}

func (c dockerProbeConn) OpenChannel(kind string, data []byte) (ssh.Channel, <-chan *ssh.Request, error) {
	var req struct {
		Path, Reserved string
		Flags          uint32
	}
	if kind != "direct-streamlocal@openssh.com" || ssh.Unmarshal(data, &req) != nil || req.Path != "/var/run/docker.sock" {
		return nil, nil, access.ErrDenied
	}
	client, server := net.Pipe()
	go func() {
		defer server.Close()
		r, err := http.ReadRequest(bufio.NewReader(server))
		if err != nil || r.Method != "GET" || r.RequestURI != "/v1.48/info" {
			return
		}
		fmt.Fprintf(server, "HTTP/1.1 200 OK\r\nConnection: close\r\n\r\n{\"ID\":%q,\"OSType\":\"linux\",\"Architecture\":\"x86_64\"}", c.engine)
	}()
	ch := make(chan *ssh.Request)
	close(ch)
	return dockerProbeChannel{client}, ch, nil
}

func TestContainerDetectAndBindDocker(t *testing.T) {
	h := newContainerLab(t, "test")
	s := h.service
	p := s.Policies[0]
	s.Policies = nil
	calls := 0
	s.Discover = func(ctx context.Context, _ access.Subject, _ remote.Target, guard control.Guard, do func(*ssh.Client) error) error {
		calls++
		if err := h.db.Write(ctx, guard); err != nil {
			return err
		}
		return do(&ssh.Client{Conn: dockerProbeConn{engine: p.Engine}})
	}
	if _, err := s.DetectDocker(h.actor, h.source); err == nil || calls != 0 {
		t.Fatal("unauthorized probe", err)
	}
	h.bind(t, h.user, h.create(t, "bind Docker", "containers.read", "containers.bind"), domain.Whole)
	in, err := s.DetectDocker(h.actor, h.source)
	if err != nil || in.Token == "" || in.Endpoint != (api.DockerEndpoint{Target: h.source, Platform: p.Platform, Engine: p.Engine, Fingerprint: p.Fingerprint}) {
		t.Fatal("detect", err, in.Endpoint)
	}
	checkCount := func(want int) {
		t.Helper()
		v, err := s.List(h.actor, api.ContainerQuery{ProjectID: p.Project})
		if err != nil || len(v.Targets) != want || want == 1 && v.Targets[0].ContainerTarget != h.source {
			t.Fatal("bound targets", err, v.Targets)
		}
	}
	checkCount(0)
	changed := in
	changed.Endpoint.Engine += "-changed"
	if _, err = s.BindDocker(h.actor, changed); err == nil {
		t.Fatal("accepted unobserved engine")
	}
	if _, err = s.BindDocker(h.actor, in); err != nil {
		t.Fatal("bind", err)
	}
	checkCount(1)
	if _, err = s.Inventory(h.actor, h.source); err != nil {
		t.Fatal("online policy not usable", err)
	}
	if _, err = s.BindDocker(h.actor, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("duplicate", err)
	}
	s.Policies = []control.Policy{p}
	checkCount(0)
}
