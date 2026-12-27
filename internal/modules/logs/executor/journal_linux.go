package executor

import (
	"context"
	"os/exec"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/modules/logs/records"
)

func journalArgs(unit, bookmark string) []string {
	args := []string{"--no-pager", "--quiet", "--output=json", "--unit", unit}
	if bookmark != "" {
		return append(args, "--cursor", bookmark)
	}
	return append(args, "--lines", "64")
}

func journalBatch(unit string, b *contract.Batch) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "journalctl", journalArgs(unit, b.Next.Bookmark)...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	err = records.Journal(pipe, b)
	if err != nil || b.More {
		// Stop at the lookahead record without advancing past it.
		cancel()
		_ = pipe.Close()
		_ = cmd.Wait()
		return err
	}
	return cmd.Wait()
}
