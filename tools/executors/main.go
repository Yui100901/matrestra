// Command executors prepares the static Linux programs embedded by the
// selected Go packages. Run on the build machine, never on a target.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/tools/executors/pack"
)

var programs = []struct{ command, dir string }{
	{"matrestra-delivery-exec", "internal/modules/delivery/runner/payload"},
	{"matrestra-ops-exec", "internal/platform/remote/operations/payload"},
}

var supported = []string{"amd64", "arm64", "arm", "386", "riscv64", "ppc64le", "s390x"}

func install(command, dir, arch string) error {
	data, err := pack.Image(command, arch)
	if err != nil {
		return err
	}
	part, err := os.CreateTemp(dir, ".pack-*")
	if err != nil {
		return err
	}
	defer os.Remove(part.Name())
	_, err = part.Write(data)
	if err = errors.Join(err, part.Close()); err != nil {
		return err
	}
	return os.Rename(part.Name(), filepath.Join(dir, arch+".gz"))
}

func run() error {
	file, err := exec.Command("go", "env", "GOMOD").Output()
	if err != nil {
		return err
	}
	root := filepath.Dir(strings.TrimSpace(string(file)))
	arches := []string{"amd64", "arm64"}
	if env := os.Getenv("MATRESTRA_EXECUTOR_ARCHES"); env != "" {
		arches = strings.Split(env, ",")
	}
	for i, arch := range arches {
		if !slices.Contains(supported, arch) || slices.Contains(arches[:i], arch) {
			return fmt.Errorf("invalid or repeated Linux architecture %q", arch)
		}
	}
	for _, p := range programs {
		dir := filepath.Join(root, p.dir)
		for _, arch := range arches {
			if err := install(p.command, dir, arch); err != nil {
				return fmt.Errorf("%s linux/%s: %w", p.command, arch, err)
			}
			fmt.Printf("%s linux/%s\n", p.command, arch)
		}
		// A narrowed build must not ship stale files from a previous invocation.
		for _, name := range supported {
			if slices.Contains(arches, name) {
				continue
			}
			if err := os.Remove(filepath.Join(dir, name+".gz")); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
