package runner

import (
	"encoding/json"
	"io"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/wire"
	"github.com/Yui100901/matrestra/internal/platform/remote"
	"github.com/Yui100901/matrestra/internal/platform/remote/operations"
	"github.com/Yui100901/matrestra/internal/platform/target"
)

func streamCommand(client remote.Session, req wire.Request, progress func(string, string) bool) (api.OpsResult, error) {
	var out api.OpsResult
	err := operations.CommandStream(client, req, func(r io.Reader, stop func(bool)) error {
		var err error
		out, err = readFrames(r, stop, progress)
		return err
	})
	if err != nil {
		return api.OpsResult{}, err
	}
	return out, nil
}

func readFrames(r io.Reader, stop func(bool), progress func(string, string) bool) (api.OpsResult, error) {
	fail := api.OpsResult{}
	limited := &io.LimitedReader{R: r, N: (1 << 20) + 1}
	d := json.NewDecoder(limited)
	d.DisallowUnknownFields()
	stopped := false
	stdout, stderr := 0, 0
	for i := 0; i < 48; i++ {
		var frame *wire.SessionFrame
		if d.Decode(&frame) != nil || frame == nil {
			return fail, remote.ErrRemote
		}
		if result := frame.Result; result != nil {
			stop(false)
			if frame.Output != "" || frame.Stderr != "" || d.Decode(new(any)) != io.EOF || limited.N <= 0 ||
				len(result.Output) > target.LogLimit || len(result.Stderr) > target.LogLimit || result.Status == "stopped" && !stopped {
				return fail, remote.ErrRemote
			}
			return *result, nil
		}
		stdout += len(frame.Output)
		stderr += len(frame.Stderr)
		if stdout > target.LogLimit || stderr > target.LogLimit ||
			frame.Output != "" && !strings.HasSuffix(frame.Output, "\n") || frame.Stderr != "" && !strings.HasSuffix(frame.Stderr, "\n") {
			return fail, remote.ErrRemote
		}
		if !stopped && !progress(frame.Output, frame.Stderr) {
			stopped = true
			stop(true)
		}
	}
	return fail, remote.ErrRemote
}
