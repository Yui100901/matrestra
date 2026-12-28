package executor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/wire"
	"github.com/Yui100901/matrestra/internal/platform/runtimeenv"
	"github.com/Yui100901/matrestra/internal/platform/target"
	"golang.org/x/sys/unix"
)

// There is deliberately no disk fallback for job inputs. Check the effective
// seals rather than assuming support from the kernel release or tool version.
func seal(name string, data []byte) (*os.File, error) {
	fd, err := unix.MemfdCreate(name, unix.MFD_ALLOW_SEALING|unix.MFD_CLOEXEC)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), name)
	const seals = unix.F_SEAL_WRITE | unix.F_SEAL_GROW | unix.F_SEAL_SHRINK | unix.F_SEAL_SEAL
	if _, err = f.Write(data); err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	if err == nil {
		_, err = unix.FcntlInt(f.Fd(), unix.F_ADD_SEALS, seals)
	}
	if err == nil {
		var got int
		got, err = unix.FcntlInt(f.Fd(), unix.F_GET_SEALS, 0)
		if got&seals != seals {
			err = target.ErrUnsafe
		}
	}
	if err == nil {
		_, err = os.Stat(fmt.Sprintf("/proc/self/fd/%d", fd))
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func execute(r wire.Build, base string, mount func(string, []byte) (*os.File, error)) wire.Reply {
	failed := wire.Reply{Status: "failed", Exit: -1, Failure: "seal_unavailable"}
	pins := r.Pins
	if pins == nil {
		pins = []api.RepoPin{}
	}
	manifest, err := json.Marshal(map[string]any{"parameters": r.Parameters, "repositories": pins})
	if err != nil {
		return failed
	}
	cmd := exec.Command("/bin/sh", "-eu")
	cmd.Dir = base + "/work"
	cmd.Env = []string{"HOME=" + base, "TMPDIR=" + base, "LANG=C.UTF-8", "PATH=/usr/local/bin:/usr/bin:/bin", "MATRESTRA_WORKSPACE=" + cmd.Dir, "MATRESTRA_OUTPUT=" + base + "/value"}
	for key, value := range r.Env {
		if strings.HasPrefix(key, "MATRESTRA_") && !strings.Contains(key, "=") {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	for name, value := range r.Variables {
		if !runtimeenv.Valid(name, value) {
			return wire.Reply{Status: "failed", Exit: -1, Failure: "invalid_variable"}
		}
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	for _, p := range r.Pins {
		if !strings.Contains(p.Alias, "=") {
			cmd.Env = append(cmd.Env, "MATRESTRA_REPO_"+strings.ToUpper(p.Alias)+"_DIR="+cmd.Dir+"/"+p.Directory)
		}
	}
	defer func() {
		for _, f := range cmd.ExtraFiles {
			f.Close()
		}
	}()
	add := func(name string, data []byte) (string, error) {
		f, err := mount(name, data)
		if err != nil {
			return "", err
		}
		path := fmt.Sprintf("/proc/self/fd/%d", 3+len(cmd.ExtraFiles))
		cmd.ExtraFiles = append(cmd.ExtraFiles, f)
		return path, nil
	}
	path, err := add("manifest", manifest)
	if err != nil {
		return failed
	}
	cmd.Env = append(cmd.Env, "MATRESTRA_MANIFEST="+path)
	private := len(r.Secret) != 0
	if private {
		path, err = add("input", r.Secret)
		if err != nil {
			return failed
		}
		cmd.Env = append(cmd.Env, "MATRESTRA_SECRET_FILE="+path)
	}
	path, err = add("step", []byte(r.Script))
	if err != nil {
		return failed
	}
	cmd.Args = append(cmd.Args, path)
	var log target.Capture
	if !private && !r.PrivateEnvironment {
		cmd.Stdout = &log
		cmd.Stderr = &log
	}
	code, expired, err := target.Run(cmd, time.Duration(r.Timeout)*time.Second)
	result := wire.Reply{Status: "failed", Exit: code}
	if expired {
		result.Status = "timeout"
	} else if err == nil && code == 0 {
		result.Status = "success"
	}
	if len(log) > target.LogLimit {
		end := max(0, bytes.LastIndexByte(log, '\n'))
		result.Log = string(log[:end]) + "\n[truncated]"
	} else {
		result.Log = string(log)
	}
	return result
}
