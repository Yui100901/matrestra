package target

import (
	"fmt"
	"io"
	"os"
	"runtime"

	"golang.org/x/sys/unix"
)

type Handler func(io.Reader, io.Writer) error

// Main runs one fixed mode. Do not read a job (which can include a secret)
// until the controller has checked the executor version, mode and platform.
func Main(handlers map[string]Handler) {
	unix.Umask(0077)
	if len(os.Args) != 3 || os.Args[1] != runtime.GOARCH || handlers[os.Args[2]] == nil {
		os.Exit(2)
	}
	action := os.Args[2]
	if _, err := fmt.Fprintln(os.Stdout, "matrestra-v1", runtime.GOARCH, action); err != nil {
		os.Exit(2)
	}
	if err := handlers[action](os.Stdin, os.Stdout); err != nil {
		os.Exit(1)
	}
}
