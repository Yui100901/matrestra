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
