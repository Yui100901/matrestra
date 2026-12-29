//go:build complete && linux

package host

import (
	"fmt"
	"os"
	"syscall"
)

func sampleProcess() (int64, int64, int64) {
	var usage syscall.Rusage
	var virtual, resident int64
	data, err := os.ReadFile("/proc/self/statm")
	files, fdErr := os.ReadDir("/proc/self/fd")
	if err != nil || fdErr != nil || syscall.Getrusage(syscall.RUSAGE_SELF, &usage) != nil {
		return -1, -1, -1
	}
	if _, err = fmt.Sscan(string(data), &virtual, &resident); err != nil {
		return -1, -1, -1
	}
	return (usage.Utime.Nano() + usage.Stime.Nano()) / 1000, resident * int64(os.Getpagesize()), int64(len(files))
}
