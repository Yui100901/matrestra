// Package executor runs one controller-selected operation. Argument lists
// come from the reviewed policy and are never expanded by a login shell.
package executor

import (
	"bufio"
	"encoding/json"
	"io"
	"os/exec"
	"slices"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain/constraints"
	"github.com/Yui100901/matrestra/internal/modules/ops/wire"
	"github.com/Yui100901/matrestra/internal/platform/target"
	"golang.org/x/sys/unix"
)

func Invoke(input io.Reader, output io.Writer) error {
	reader := bufio.NewReaderSize(input, (64<<10)+2)
	if b, err := reader.Peek(1); err == nil && b[0] == '!' {
		return commandSession(reader, output)
	}
	var req wire.Request
	if err := target.Request(reader, &req); err != nil {
		return err
	}
	if req.Kind == "write" && req.RestoreRun == "" {
		if !constraints.ValidFile(req.Content, req.Validation) || req.ContentDigest != constraints.FileDigest(req.Content) {
			return target.ErrUnsafe
		}
	} else if req.Validation != "" || req.ContentDigest != "" {
		return target.ErrUnsafe
	}
	if req.ReloadPath != "" && (req.Kind != "command" || !constraints.ValidRoot(req.Root) || !constraints.Relative(req.ReloadPath) ||
		req.Path != "" || req.Expected != "missing" && !constraints.ValidDigest(req.Expected)) {
		return target.ErrUnsafe
	}
	result := api.OpsResult{Status: "success"}
	switch req.Kind {
	case "read", "write":
		if req.Baseline != "" && !constraints.ValidDigest(req.Baseline) {
			return target.ErrUnsafe
		}
		if !constraints.ValidRoot(req.Root) || !constraints.Relative(req.Path) || len(req.Content) > target.LogLimit || len(req.Args) != 0 {
			return target.ErrUnsafe
		}
		if err := files(req, &result); err != nil {
			return err
		}
	case "command", "restart", "offline":
		if !constraints.ValidArgs(req.Args) || req.Timeout < 1 || req.Timeout > 8 {
			return target.ErrUnsafe
		}
		if req.Kind != "command" {
			action := "reboot"
			if req.Kind == "offline" {
				action = "poweroff"
			}
			if !slices.Equal(req.Args, []string{"/usr/bin/systemctl", "--no-block", action}) {
				return target.ErrUnsafe
			}
		}
		if req.ReloadPath != "" {
			req.Path = req.ReloadPath
			if err := files(req, &result); err != nil {
				return err
			}
		} else if err := command(req, &result); err != nil {
			return err
		}
	default:
		return target.ErrUnsafe
	}
	return json.NewEncoder(output).Encode(result)
}

func command(req wire.Request, result *api.OpsResult) error {
	if unix.Access(req.Args[0], unix.X_OK) != nil {
		result.Status, result.Exit = "blocked", -1
		return nil
	}
	if req.Check {
		return nil
	}
	started := time.Now()
	cmd := exec.Command(req.Args[0], req.Args[1:]...)
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
	var stdout, stderr target.Capture
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	code, expired, err := target.Run(cmd, time.Duration(req.Timeout)*time.Second)
	if err != nil && !expired {
		return err
	}
	result.Exit = code
	if expired {
		result.Status, result.Exit = "timeout", -1
	} else if code != 0 {
		result.Status, result.Retryable = "failed", code == 75
	}
	result.Output, result.Stderr = stdout.Text(), stderr.Text()
	result.DurationMs = max(1, time.Since(started).Milliseconds())
	return nil
}
