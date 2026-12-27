package remote

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"golang.org/x/crypto/ssh"
)

// A one-use loopback SSH subsystem echoes stdin instead of executing any
// code. Both directions exceed an SSH window, forcing real backpressure.
func echo(t *testing.T, status uint32) Session {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(key)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(60 * time.Second))
		conn, channels, global, err := ssh.NewServerConn(c, cfg)
		if err != nil {
			return
		}
		defer conn.Close()
		defer conn.Wait() // let the peer drain the channel before closing the TCP session
		go ssh.DiscardRequests(global)
		offer, ok := <-channels
		if !ok || offer.ChannelType() != "session" {
			return
		}
		ch, requests, err := offer.Accept()
		if err != nil {
			return
		}
		defer ch.Close()
		exec, ok := <-requests
		if !ok || exec.Type != "exec" {
			return
		}
		var arg struct{ Command string }
		if ssh.Unmarshal(exec.Payload, &arg) != nil || arg.Command != Bootstrap() {
			_ = exec.Reply(false, nil)
			return
		}
		if err := exec.Reply(true, nil); err != nil {
			return
		}
		if !fixtureHandshake(ch) {
			return
		}
		_, _ = io.Copy(ch, ch)
		_ = ch.CloseWrite()
		_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
	}()
	c, err := ssh.Dial("tcp", l.Addr().String(), &ssh.ClientConfig{User: "fixture", HostKeyCallback: ssh.FixedHostKey(key.PublicKey()), Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return Session{Client: c, Recheck: func() error { return nil }}
}

func mockBundle() *Bundle {
	var data bytes.Buffer
	z := gzip.NewWriter(&data)
	_, _ = z.Write([]byte("test image"))
	_ = z.Close()
	return NewBundle(fstest.MapFS{"payload/amd64.gz": &fstest.MapFile{Data: data.Bytes()}})
}
func fixtureHandshake(ch ssh.Channel) bool {
	_, _ = fmt.Fprintln(ch, "matrestra-v1 Linux x86_64")
	r := bufio.NewReader(ch)
	header := line(r)
	if header != fmt.Sprintf("10 %x amd64 build", sha256.Sum256([]byte("test image"))) {
		return false
	}
	raw := make([]byte, 10)
	if _, err := io.ReadFull(r, raw); err != nil || string(raw) != "test image" {
		return false
	}
	_, _ = fmt.Fprintln(ch, "matrestra-v1 amd64 build")
	return true
}
func TestHandshakeStopsBeforeJob(t *testing.T) {
	for _, reply := range []string{"", "bad\n", "matrestra-v1 Linux armv7l\n", "matrestra-v1 Linux x86_64\nmatrestra-v1 arm64 build\n", "matrestra-v1 Linux x86_64\nmatrestra-v1 amd64 ops\n"} {
		if err := mockBundle().start("build", io.Discard, bufio.NewReader(strings.NewReader(reply))); err == nil {
			t.Fatal("accepted mismatched reply")
		}
	}
}
func TestRunnerStream(t *testing.T) {
	bundle := mockBundle()
	payload := bytes.Repeat([]byte{0, 255, 42, 99}, 1<<16)
	from, to := sha256.New(), sha256.New()
	var readers []io.Reader
	for i := 0; i < 133; i++ {
		readers = append(readers, bytes.NewReader(payload))
		from.Write(payload)
	}
	err := bundle.Stream(echo(t, 0), "build", io.MultiReader(readers...), func(r io.Reader) error {
		_, err := io.Copy(to, r)
		return err
	})
	if err != nil || !bytes.Equal(from.Sum(nil), to.Sum(nil)) {
		t.Fatal("transfer", err)
	}
	for _, tc := range []struct {
		code uint32
		read int64
		want error
	}{
		{1, int64(len(payload)), ErrRemote}, {0, 3, ErrRemote}, {0, -1, io.ErrUnexpectedEOF},
	} {
		err := bundle.Stream(echo(t, tc.code), "build", bytes.NewReader(payload), func(r io.Reader) error {
			if tc.read < 0 {
				return io.ErrUnexpectedEOF
			}
			_, err := io.CopyN(io.Discard, r, tc.read)
			return err
		})
		if !errors.Is(err, tc.want) {
			t.Fatal(tc, err)
		}
	}
}

func TestRecheckBeforeSendingInput(t *testing.T) {
	revoked := errors.New("permission changed")
	for _, err := range []error{revoked, context.Canceled} {
		c := echo(t, 0)
		checked := 0
		c.Recheck = func() error { checked++; return err }
		input := strings.NewReader("confidential input")
		before := input.Len()
		got := mockBundle().Stream(c, "build", input, func(io.Reader) error {
			t.Fatal("attempted to read a job response")
			return nil
		})
		if !errors.Is(got, err) || checked != 1 || input.Len() != before {
			t.Fatal("sent revoked input", got, checked)
		}
	}
}
