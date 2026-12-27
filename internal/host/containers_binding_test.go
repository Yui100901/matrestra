package host

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"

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
