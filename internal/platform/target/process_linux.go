package target

import (
	"context"
	"errors"
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Run kills the whole job on timeout and cleans up background children when
// the leader exits. WNOWAIT reserves the leader PID until all group signals
// are sent. WaitDelay bounds pipe draining even if a child left the group.
func Run(cmd *exec.Cmd, timeout time.Duration) (code int, timedOut bool, err error) {
	return RunContext(context.Background(), cmd, timeout)
}

// RunContext also closes the whole group on an authenticated stop or a
// lost controller. Join both signal paths before reaping the leader.
func RunContext(ctx context.Context, cmd *exec.Cmd, timeout time.Duration) (code int, timedOut bool, err error) {
	if err := ctx.Err(); err != nil {
		return -1, false, err
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		return -1, false, err
	}
	pid := cmd.Process.Pid
	killed := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = unix.Kill(-pid, unix.SIGKILL)
		close(killed)
	})
	fired := make(chan struct{})
	timer := time.AfterFunc(timeout, func() {
		_ = unix.Kill(-pid, unix.SIGKILL)
		close(fired)
	})
	var info unix.Siginfo
	for {
		err = unix.Waitid(unix.P_PID, pid, &info, unix.WEXITED|unix.WNOWAIT, nil)
		if !errors.Is(err, unix.EINTR) {
			break
		}
	}
	if timedOut = !timer.Stop(); timedOut {
		<-fired
	}
	if !stop() {
		<-killed
	}
	if !errors.Is(err, unix.ECHILD) {
		_ = unix.Kill(-pid, unix.SIGKILL)
	}
	waitErr := cmd.Wait()
	if err != nil {
		return -1, timedOut, err
	}
	var exit *exec.ExitError
	if waitErr != nil && !errors.As(waitErr, &exit) {
		return -1, timedOut, waitErr
	}
	if st, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && st.Signaled() {
		return -int(st.Signal()), timedOut, nil
	}
	return cmd.ProcessState.ExitCode(), timedOut, nil
}
