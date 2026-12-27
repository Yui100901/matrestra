package remote

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/internal/platform/remote/preflight"
	"golang.org/x/crypto/ssh"
)

func TestScriptDispatchBoundary(t *testing.T) {
	p := Script{Source: "# test only", Ready: "matrestra-sh-v1 fixture"}
	const missing = "matrestra-sh-v1 unavailable"
	denied := errors.New("revoked")
	for _, test := range []struct {
		name, hello string
		guard       error
		status      int
		want        error
		sent        bool
	}{
		{"ok", p.Ready, nil, 0, nil, true},
		{"failure", p.Ready, nil, 75, nil, true},
		{"missing status", p.Ready, nil, -1, ErrRemote, true},
		{"invalid status", p.Ready, nil, 999, ErrRemote, true},
		{"revoked", p.Ready, denied, 0, denied, false},
		{"wrong mode", "matrestra-sh-v1 other", nil, 0, preflight.ErrBootstrap, false},
		{"wrong platform", "matrestra-sh-v1 platform", nil, 0, preflight.ErrPlatform, false},
		{"no tool", missing, nil, 0, ErrUnavailable, false},
		{"uncertain", missing, nil, -1, preflight.ErrBootstrap, false},
		{"invalid refusal", missing + "\nextra", nil, 0, preflight.ErrBootstrap, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := make(chan string, 1)
			c := loopback(t, p.Command(), func(ch ssh.Channel) {
				_, _ = fmt.Fprintln(ch, test.hello)
				raw, _ := io.ReadAll(ch)
				input <- string(raw)
				if len(raw) > 0 {
					_, _ = io.WriteString(ch, "output")
					_, _ = io.WriteString(ch.Stderr(), "warning")
				}
				if test.status >= 0 {
					_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{uint32(test.status)}))
				}
			})
			rechecks := 0
			c.Recheck = func() error {
				rechecks++
				return test.guard
			}
			var stdout, stderr strings.Builder
			code, err := p.Run(c, "sensitive\n", &stderr, func(r io.Reader) error {
				_, err := io.Copy(&stdout, r)
				return err
			})
			if !errors.Is(err, test.want) || err == nil && code != test.status || (test.hello == p.Ready) != (rechecks == 1) {
				t.Fatal("status", code, err, "guard calls", rechecks)
			}
			if err == nil && (stdout.String() != "output" || stderr.String() != "warning") {
				t.Fatal("lost output")
			}
			select {
			case got := <-input:
				if (!test.sent && got != "") || (test.sent && got != "sensitive\n") {
					t.Fatal("incorrect request")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("SSH channel still open")
			}
		})
	}
}
