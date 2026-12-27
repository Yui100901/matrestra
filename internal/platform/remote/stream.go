// Package remote runs fixed tools on authenticated, host-key-checked SSH
// connections. No user field is interpolated into an SSH command.
package remote

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"sync"

	"github.com/Yui100901/matrestra/internal/platform/remote/preflight"
	"golang.org/x/crypto/ssh"
)

var ErrRemote = errors.New("remote helper unavailable")

//go:embed bootstrap.sh
var bootstrap string

// Bootstrap returns the only program accepted by the entry point. The target
// may use a non-POSIX login shell, so explicitly select /bin/sh.
func Bootstrap() string {
	return "/bin/sh -c '" + strings.ReplaceAll(bootstrap, "'", "'\"'\"'") + "'"
}

func archFor(header string) string {
	switch header {
	case "matrestra-v2 Linux x86_64", "matrestra-v2 Linux amd64":
		return "amd64"
	case "matrestra-v2 Linux aarch64", "matrestra-v2 Linux arm64":
		return "arm64"
	case "matrestra-v2 Linux armv7l":
		return "arm"
	case "matrestra-v2 Linux i686":
		return "386"
	case "matrestra-v2 Linux riscv64":
		return "riscv64"
	case "matrestra-v2 Linux ppc64le":
		return "ppc64le"
	case "matrestra-v2 Linux s390x":
		return "s390x"
	}
	return ""
}

// A Bundle belongs to the installed module. It contains only build-time
// assets; nothing is fetched, compiled or selected by a request at runtime.
type Bundle struct {
	files  fs.FS
	images sync.Map
}

func NewBundle(files fs.FS) *Bundle { return &Bundle{files: files} }

type image struct {
	data   []byte
	digest [32]byte
}

func (b *Bundle) load(arch string) (*image, error) {
	if arch == "" {
		return nil, preflight.ErrPlatform
	}
	if cached, ok := b.images.Load(arch); ok {
		return cached.(*image), nil
	}
	f, err := b.files.Open("payload/" + arch + ".gz")
	if err != nil {
		return nil, preflight.ErrPlatform
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return nil, preflight.ErrPlatform
	}
	defer z.Close()
	raw, err := io.ReadAll(z)
	if err != nil || len(raw) == 0 {
		return nil, preflight.ErrPlatform
	}
	cached, _ := b.images.LoadOrStore(arch, &image{data: raw, digest: sha256.Sum256(raw)})
	return cached.(*image), nil
}

func line(out *bufio.Reader) string {
	p, err := out.ReadSlice('\n')
	if err != nil {
		return ""
	}
	return string(p[:len(p)-1])
}

func (b *Bundle) start(action string, in io.Writer, out *bufio.Reader) error {
	switch action {
	case "build", "deploy", "logs", "ops":
	default:
		return preflight.ErrBootstrap
	}
	platform := line(out)
	if platform == "" {
		return preflight.ErrBootstrap
	}
	arch := archFor(platform)
	img, err := b.load(arch)
	if err != nil {
		return err
	}
	if _, err = fmt.Fprintf(in, "%d %x %s %s\n", len(img.data), img.digest, arch, action); err != nil {
		return preflight.ErrBootstrap
	}
	// Only the target can attest to the presence of a verified local copy.
	// Do not infer hits from a previous connection, a host name or a task.
	switch line(out) {
	case fmt.Sprintf("matrestra-v2 cached %x", img.digest):
	case fmt.Sprintf("matrestra-v2 upload %x", img.digest):
		if _, err = io.Copy(in, bytes.NewReader(img.data)); err != nil {
			return preflight.ErrBootstrap
		}
	default:
		return preflight.ErrBootstrap
	}
	if line(out) != "matrestra-v1 "+arch+" "+action {
		return preflight.ErrBootstrap
	}
	return nil
}

// Session couples the host-key-checked connection to the application's live
// guard. Transferring a program may take time. A role, node binding, task or
// credential may no longer be valid when the target announces readiness.
type Session struct {
	Client  *ssh.Client
	Recheck func() error
}

// Stream releases a single job only after checksum verification and a
// mode-specific ready message. An interrupted operation is never resent.
func (b *Bundle) Stream(c Session, action string, input io.Reader, receive func(io.Reader) error) error {
	if c.Client == nil || c.Recheck == nil {
		return ErrRemote
	}
	session, err := c.Client.NewSession()
	if err != nil {
		return ErrRemote
	}
	defer session.Close()
	stdin, err := session.StdinPipe()
	if err != nil {
		return ErrRemote
	}
	session.Stderr = io.Discard
	stdout, err := session.StdoutPipe()
	if err != nil {
		return ErrRemote
	}
	if err = session.Start(Bootstrap()); err != nil {
		return preflight.ErrBootstrap
	}
	out := bufio.NewReader(stdout)
	if err = b.start(action, stdin, out); err == nil {
		err = c.Recheck()
	}
	if err != nil {
		_ = stdin.Close()
		_ = session.Close()
		_ = session.Wait()
		return err
	}
	sent := make(chan error, 1)
	go func() {
		_, err := io.Copy(stdin, input)
		sent <- errors.Join(err, stdin.Close())
	}()
	err = receive(out)
	if err == nil {
		if _, tail := out.ReadByte(); tail != io.EOF {
			err = ErrRemote
		}
	}
	if err != nil {
		// Release both SSH windows and join the writer before the caller
		// can close its source or discard its credentials.
		_ = session.Close()
		_ = session.Wait()
		<-sent
		return err
	}
	waitErr := session.Wait()
	if writeErr := <-sent; waitErr != nil || writeErr != nil {
		return ErrRemote
	}
	return nil
}
