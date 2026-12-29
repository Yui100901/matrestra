package remote

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"golang.org/x/crypto/ssh"
)

// The loopback peer accepts the entire job, then closes the SSH channel
// without an exit status. It never runs the bootstrap or the job.
func TestRecoverySnapshotSSHDisconnectAfterInput(t *testing.T) {
	input := bytes.Repeat([]byte("recovery fixture\n"), 32)
	received := make(chan []byte, 1)
	session := loopback(t, Bootstrap(), func(ch ssh.Channel) {
		if !fixtureHandshake(ch, true) {
			return
		}
		body, err := io.ReadAll(ch)
		if err == nil {
			received <- body
		}
	})
	checks := 0
	session.Recheck = func() error { checks++; return nil }
	err := mockBundle().Stream(session, "build", bytes.NewReader(input), func(r io.Reader) error {
		_, err := io.Copy(io.Discard, r)
		return err
	})
	if !errors.Is(err, ErrRemote) || checks != 1 {
		t.Fatal("missing receipt treated as success or retried", err, checks)
	}
	select {
	case body := <-received:
		if !bytes.Equal(body, input) {
			t.Fatal("unexpected job input")
		}
	default:
		t.Fatal("disconnect occurred before dispatch")
	}
}
