package app

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

func TestMountLinuxAllocationAndWorkspaceDrift(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("Linux mount inspection requires Python 3")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, python, "-I", "-B", "mount_scan_test.py").CombinedOutput(); err != nil {
		t.Fatalf("mount scanner: %v %s", err, out)
	}
}
