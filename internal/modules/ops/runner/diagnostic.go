package runner

import (
	_ "embed"
	"io"
	"slices"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/remote"
	"github.com/Yui100901/matrestra/internal/platform/target"
)

//go:embed diagnostic.sh
var diagnosticSource string

// Diagnostic identifies the exact SSH program for fixed read-only checks.
func Diagnostic() remote.Script {
	return remote.Script{Source: diagnosticSource, Ready: "matrestra-sh-v1 diagnostic"}
}

func builtins() map[string][]string {
	return map[string][]string{
		"uptime": {"/usr/bin/uptime"}, "kernel": {"/usr/bin/uname", "-sr"}, "disk": {"/usr/bin/df", "-Pk", "/"},
	}
}

func simple(name, preset string, args []string, timeout int) bool {
	return preset == "" && timeout == 8 && len(args) > 0 && slices.Equal(args, builtins()[name])
}

func diagnose(c remote.Session, name string, check bool) (api.OpsResult, error) {
	verb := "run"
	if check {
		verb = "check"
	}
	var stdout, stderr target.Capture
	started := time.Now()
	code, err := Diagnostic().Run(c, verb+" "+name+"\n", &stderr, func(r io.Reader) error {
		_, err := io.Copy(&stdout, r)
		return err
	})
	if err != nil {
		return api.OpsResult{}, err
	}
	if code == 125 || code == 126 || code == 127 {
		return api.OpsResult{Status: "blocked", Exit: -1}, nil
	}
	result := api.OpsResult{Status: "success", Exit: code}
	if check {
		if code != 0 || len(stdout) != 0 || len(stderr) != 0 {
			return api.OpsResult{}, remote.ErrRemote
		}
		return result, nil
	}
	switch code {
	case 0:
	case 124, 137:
		result.Status, result.Exit = "timeout", -1
	default:
		result.Status, result.Retryable = "failed", code == 75
	}
	result.Output, result.Stderr = stdout.Text(), stderr.Text()
	result.DurationMs = max(1, time.Since(started).Milliseconds())
	return result, nil
}
