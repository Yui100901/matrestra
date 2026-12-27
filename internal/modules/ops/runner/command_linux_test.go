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

func TestFixedDiagnostic(t *testing.T) {
	for _, tool := range []string{"timeout", "env"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("optional tool missing", tool)
		}
	}
	p := Diagnostic()
	for _, tc := range []struct {
		body string
		exit int
	}{
		{"run kernel\n", 0}, {"check kernel\n", 0},
		{"run kernel; echo forged\n", 125}, {"run kernel\nrun disk\n", 125},
		{"run kernel\npartial", 125}, {"run /usr/bin/date\n", 125}, {"bad kernel\n", 125},
	} {
		cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", p.Command())
		cmd.Stdin = strings.NewReader(tc.body)
		out, err := cmd.Output()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.exit {
			t.Fatal("unexpected exit", tc.body, err)
		}
		want := p.Ready + "\n"
		if tc.body == "run kernel\n" {
			kernel, err := exec.Command("/usr/bin/uname", "-sr").Output()
			if err != nil {
				t.Fatal(err)
			}
			want += string(kernel)
		}
		if string(out) != want {
			t.Fatal("unexpected diagnostic output", tc.body, string(out))
		}
	}
}
