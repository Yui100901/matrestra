package runner

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/executor"
)

func TestLocalCommandStreams(t *testing.T) {
	run := func(args ...string) api.OpsResult {
		t.Helper()
		data, _ := json.Marshal(map[string]any{"Kind": "command", "Args": args, "Timeout": 1, "Check": false})
		var out bytes.Buffer
		err := executor.Invoke(bytes.NewReader(data), &out)
		var result api.OpsResult
		if err != nil || json.Unmarshal(out.Bytes(), &result) != nil || result.DurationMs < 1 {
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
	got := run("/bin/sh", "-c", `echo normal; echo warning >&2; exit 7`)
	if got.Exit != 7 || got.Status != "failed" || got.Retryable || got.Output != "normal\n" || got.Stderr != "warning\n" {
		t.Fatal("mixed output streams")
	}
	got = run("/bin/sh", "-c", `head -c 200000 /dev/zero; head -c 200000 /dev/zero >&2`)
	if got.Exit != 0 || got.Output != "[输出超限]" || got.Stderr != "[输出超限]" {
		t.Fatal("stream limit")
	}
	got = run("/bin/sh", "-c", `echo started; sleep 5`)
	if got.Status != "timeout" || got.Exit != -1 || got.Retryable || !strings.Contains(got.Output, "started") {
		t.Fatal("missing timeout receipt")
	}
}
