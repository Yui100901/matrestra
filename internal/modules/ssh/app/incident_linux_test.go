package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
)

// Exercise the same embedded command, quoting and handshake as the SSH
// transport on the local Linux CI runner. Never print process or port data.
func TestLinuxIncidentProgram(t *testing.T) {
	for _, program := range []string{"python3", "timeout", "du", "df"} {
		if _, err := exec.LookPath(program); err != nil {
			t.Skip("optional resource tool unavailable")
		}
	}
	run := func(roots []string) []byte {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		raw, err := json.Marshal(roots)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, "sh", "-c", incidentTool.Command())
		cmd.Stdin = strings.NewReader(string(raw) + "\n")
		output, err := cmd.Output()
		prefix, body, ok := bytes.Cut(output, []byte("\n"))
		if err != nil || !ok || string(prefix) != incidentTool.Ready || len(body) > 128<<10 {
			t.Fatal("incident tool did not complete the expected protocol", err)
		}
		return body
	}
	sample, err := decodeIncident(run([]string{}))
	if err != nil || sample.IntervalMS < 500 || len(sample.CPU) == 0 || len(sample.Memory) == 0 {
		t.Fatal("invalid local Linux snapshot", err)
	}
	dir := t.TempDir()
	root, link := filepath.Join(dir, "approved"), filepath.Join(dir, "alias")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sample"), bytes.Repeat([]byte("x"), 8192), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	var result []api.SSHDirectoryUsage
	if json.Unmarshal(run([]string{root, link}), &result) != nil || len(result) != 2 ||
		!result[0].Complete || !filepath.IsAbs(result[0].Mount) || result[0].Bytes <= 0 || result[1].Complete {
		t.Fatal("expected measured root and rejected symbolic link")
	}
}

func TestLinuxIncidentRuntime(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python unavailable")
	}
	// Use the embedded parser against synthetic /proc records. No engine
	// or host socket is involved.
	const assertions = `
import io
container = "d" * 64
group = "0::/system.slice/docker-" + container + ".scope\n"
assert identify(group) == ("", container)
assert identify("1:cpu:/docker/" + container + "\n") == ("", container)
assert identify(group + "4:blkio:/docker/" + "a"*64 + "\n") == ("", "")
assert identify("0::/system.slice/http.service\n") == ("http.service", "")
assert identify("0::/docker/" + container[:12]) == ("", "")
def open(path, mode):
    if path.endswith("/cgroup"):
        return io.BytesIO(group.encode())
    return io.BytesIO(b"55 (app) " + b"0 "*19 + b"320")
owners = {}
assert runtime(55, b"319", owners) is None and not owners
assert runtime(55, b"320", None) == "" and not owners
assert runtime(55, b"320", owners) == "" and owners == {55: container}
`
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	src, _, ok := strings.Cut(incidentScript, `if __name__ == "__main__":`)
	if !ok {
		t.Fatal("missing script entry point")
	}
	if err := exec.CommandContext(ctx, "python3", "-I", "-c", src+assertions).Run(); err != nil {
		t.Fatal(err)
	}
}
