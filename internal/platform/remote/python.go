// Package remote executes host-owned helpers on authenticated SSH transports.
// Programs are embedded at build time. Request fields travel on stdin only.
package remote

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"golang.org/x/crypto/ssh"
)

var ErrRemote = errors.New("remote helper unavailable")

type limited struct {
	buf       bytes.Buffer
	remaining int
}

func (w *limited) Write(p []byte) (int, error) {
	if len(p) > w.remaining {
		return 0, io.ErrShortWrite
	}
	w.remaining -= len(p)
	return w.buf.Write(p)
}

// PythonStream transports an already framed input to one embedded helper.
// The response parser owns the control-message budget. No envelope or
// unbounded stdout buffer sits between the parser and the SSH window.
func PythonStream(c *ssh.Client, program string, input io.Reader, receive func(io.Reader) error) error {
	session, err := c.NewSession()
	if err != nil {
		return ErrRemote
	}
	defer session.Close()
	stdin, err := session.StdinPipe()
	if err != nil {
		return ErrRemote
	}
	session.Stderr = io.Discard
	out, err := session.StdoutPipe()
	if err != nil {
		return ErrRemote
	}
	command := "python3 -I -c '" + strings.ReplaceAll(program, "'", "'\"'\"'") + "'"
	if err := session.Start(command); err != nil {
		return ErrRemote
	}
	sent := make(chan error, 1)
	go func() {
		_, copyErr := io.Copy(stdin, input)
		sent <- errors.Join(copyErr, stdin.Close())
	}()
	if err := receive(out); err != nil {
		// A peer may still be writing. Release its SSH window and wait for
		// the session's copy goroutine before the caller closes the source.
		session.Close()
		_ = session.Wait()
		<-sent
		return err
	}
	var trailing [1]byte
	if _, err := io.ReadFull(out, trailing[:]); err != io.EOF {
		session.Close()
		_ = session.Wait()
		<-sent
		return ErrRemote
	}
	waitErr := session.Wait()
	if writeErr := <-sent; waitErr != nil || writeErr != nil {
		return ErrRemote
	}
	return nil
}

func Python(c *ssh.Client, program string, request, response any) error {
	return PythonLimit(c, program, request, response, 1<<20)
}

// PythonLimit permits a larger response only for bounded file transfers.
func PythonLimit(c *ssh.Client, program string, request, response any, limit int) error {
	if limit < 1 || limit > 32<<20 {
		return ErrRemote
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return err
	}
	session, err := c.NewSession()
	if err != nil {
		return ErrRemote
	}
	defer session.Close()
	out := &limited{remaining: limit}
	session.Stdin = bytes.NewReader(raw)
	session.Stdout = out
	session.Stderr = io.Discard
	command := "python3 -I -c '" + strings.ReplaceAll(program, "'", "'\"'\"'") + "'"
	if err := session.Run(command); err != nil {
		return ErrRemote
	}
	if json.Unmarshal(out.buf.Bytes(), response) != nil {
		return ErrRemote
	}
	return nil
}
