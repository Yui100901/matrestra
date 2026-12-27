package remote

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// A checksum mismatch, short program or unexpected operation must not start
// the supplied file. Use only a local, fixed marker executable for this test.
func TestBootstrapRejectsUnverifiedImage(t *testing.T) {
	script := "#!/bin/sh\nprintf executed\n"
	digest := sha256.Sum256([]byte(script))
	for _, tc := range []struct {
		name, body, mode string
		ok               bool
	}{
		{"valid", script, "build", true},
		{"corrupt", strings.Replace(script, "executed", "injected", 1), "build", false},
		{"truncated", script[:len(script)-1], "build", false},
		{"unknown", script, "unrecognized", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			cmd := exec.Command("/bin/sh", "-c", Bootstrap())
			cmd.Env = []string{"TMPDIR=" + dir}
			cmd.Stdin = strings.NewReader(fmt.Sprintf("%d %x amd64 %s\n%s", len(script), digest, tc.mode, tc.body))
			out, err := cmd.Output()
			if (err == nil) != tc.ok || bytes.Contains(out, []byte("executed")) != tc.ok || bytes.Contains(out, []byte("injected")) {
				t.Fatalf("unexpected bootstrap %v %q", err, out)
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
				t.Fatal("residual executor", err)
			}
		})
	}
}
