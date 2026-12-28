package remote

import (
	"bufio"
	"errors"
	"io"
	"strings"

	"github.com/Yui100901/matrestra/internal/platform/remote/preflight"
	"golang.org/x/crypto/ssh"
)

// Script is a fixed, embedded Linux tool. Only the short stdin request is
// variable. Never construct Source or Ready from an operation or user input.
type Script struct {
	Source string
	Ready  string
}

// ErrUnavailable is an explicit refusal before the request. No other
// failure permits changing transports or reissuing an operation.
var ErrUnavailable = errors.New("fixed SSH tool unavailable")

const preamble = `set -eu
umask 077
PATH=/usr/bin:/bin
export PATH
cd /
[ "$(uname -s)" = Linux ] || { echo 'matrestra-sh-v1 platform'; exit 0; }
unavailable() { echo 'matrestra-sh-v1 unavailable'; exit 0; }
command -v env >/dev/null && command -v timeout >/dev/null || unavailable
`

func shell(source string) string {
	return "/bin/sh -c '" + strings.ReplaceAll(source, "'", "'\"'\"'") + "'"
}

func (p Script) Command() string { return shell(preamble + p.Source) }

// Run requires a clean capability handshake, live authorization, a bounded
// reader and an explicit SSH exit status. An interrupted read has no result.
func (p Script) Run(c Session, request string, stderr io.Writer, receive func(io.Reader) error) (int, error) {
	return p.run(c, request, 4096, stderr, receive)
}

// RunCatalog sends a bounded server-generated list of authorized paths,
// after the same capability handshake and recheck as a short request.
func (p Script) RunCatalog(c Session, request string, stderr io.Writer, receive func(io.Reader) error) (int, error) {
	return p.run(c, request, 64<<10, stderr, receive)
}

func (p Script) run(c Session, request string, limit int, stderr io.Writer, receive func(io.Reader) error) (int, error) {
	if c.Client == nil || c.Recheck == nil || p.Ready == "" || len(request) > limit || receive == nil {
		return -1, ErrRemote
	}
	s, err := c.Client.NewSession()
	if err != nil {
		return -1, ErrRemote
	}
	defer s.Close()
	in, err := s.StdinPipe()
	if err != nil {
		return -1, ErrRemote
	}
	out, err := s.StdoutPipe()
	if err != nil {
		return -1, ErrRemote
	}
	s.Stderr = stderr
	if s.Start(p.Command()) != nil {
		return -1, preflight.ErrBootstrap
	}
	abort := func(err error) (int, error) {
		_ = s.Close()
		_ = s.Wait()
		return -1, err
	}
	r := bufio.NewReader(out)
	switch line(r) {
	case "matrestra-sh-v1 unavailable":
		_ = in.Close()
		if _, err := r.ReadByte(); err != io.EOF {
			return abort(preflight.ErrBootstrap)
		}
		if s.Wait() != nil {
			return -1, preflight.ErrBootstrap
		}
		return -1, ErrUnavailable
	case "matrestra-sh-v1 platform":
		return abort(preflight.ErrPlatform)
	case p.Ready:
	default:
		return abort(preflight.ErrBootstrap)
	}
	if err = c.Recheck(); err != nil {
		return abort(err)
	}
	if _, err = io.WriteString(in, request); err != nil || in.Close() != nil {
		return abort(ErrRemote)
	}
	if err = receive(r); err != nil {
		return abort(err)
	}
	if _, err = r.ReadByte(); err != io.EOF {
		return abort(ErrRemote)
	}
	if err = s.Wait(); err == nil {
		return 0, nil
	}
	var exit *ssh.ExitError
	if !errors.As(err, &exit) || exit.Signal() != "" || exit.ExitStatus() < 1 || exit.ExitStatus() > 255 {
		return -1, ErrRemote
	}
	return exit.ExitStatus(), nil
}
