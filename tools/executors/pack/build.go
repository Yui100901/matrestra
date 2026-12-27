// Package pack is used only on a build machine, by go generate and clean
// checkout tests. It is never linked into the controller or a target.
package pack

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

func Image(command, arch string) ([]byte, error) {
	tmp, err := os.MkdirTemp("", "matrestra-executor-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	bin := filepath.Join(tmp, "runner")
	build := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w -buildid=", "-o", bin, "github.com/Yui100901/matrestra/cmd/"+command)
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+arch, "GOAMD64=v1", "GOARM=7", "GOARM64=v8.0")
	build.Stderr = os.Stderr
	if err = build.Run(); err != nil {
		return nil, err
	}
	f, err := os.Open(bin)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var result bytes.Buffer
	z := gzip.NewWriter(&result)
	_, err = io.Copy(z, f)
	if err = errors.Join(err, z.Close()); err != nil {
		return nil, err
	}
	return result.Bytes(), nil
}
