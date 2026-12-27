package runner

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestLocalCommandStreams(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("Python 3 required for the Linux runner")
	}
	run := func(args ...string) api.OpsResult {
		t.Helper()
		data, _ := json.Marshal(map[string]any{"Kind": "command", "Args": args, "Timeout": 1, "Check": false})
		child := exec.Command(python, "-I", "-c", program)
		child.Stdin = bytes.NewReader(data)
		out, err := child.Output()
		var result api.OpsResult
		if err != nil || json.Unmarshal(out, &result) != nil || result.DurationMs < 1 {
			t.Fatal("missing structured receipt", err)
		}
		return result
	}
	c, err := New("", `{"clock":["/usr/bin/date","+%Y"]}`, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"kernel", "clock"} {
		cmd := c.Commands[name]
		want, err := exec.Command(cmd[0], cmd[1:]...).Output()
		got := run(cmd...)
		if err != nil || got.Status != "success" || got.Exit != 0 || got.Output != string(want) || got.Stderr != "" {
			t.Fatal("read-only command", name, err)
		}
	}
	got := run(python, "-I", "-c", `import sys;print("normal");print("warning",file=sys.stderr);sys.exit(7)`)
	if got.Exit != 7 || got.Status != "failed" || got.Retryable || got.Output != "normal\n" || got.Stderr != "warning\n" {
		t.Fatal("mixed output streams")
	}
	got = run(python, "-I", "-c", `import sys;print("x"*200000);print("y"*200000,file=sys.stderr)`)
	if got.Exit != 0 || got.Output != "[输出超限]" || got.Stderr != "[输出超限]" {
		t.Fatal("stream limit")
	}
	got = run(python, "-I", "-c", `import time;print("started",flush=True);time.sleep(5)`)
	if got.Status != "timeout" || got.Exit != -1 || got.Retryable || !strings.Contains(got.Output, "started") {
		t.Fatal("missing timeout receipt")
	}
}
