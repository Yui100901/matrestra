package metrics

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
)

// Exercise the exact fixed program on the disposable Linux CI host. Compare
// with independent reads there, without opening a network connection.
func TestLocalLinuxAccounting(t *testing.T) {
	out, err := exec.Command("sh", "-c", program).Output()
	if err != nil {
		t.Fatal(err)
	}
	got, status := parse(string(out))
	if (status != "ready" && status != "partial") || got.CPUs == nil || got.CPUPercent == nil ||
		got.MemoryBytes == nil || got.AvailableBytes == nil {
		t.Fatal("missing Linux sample", status)
	}
	stat, err := os.ReadFile("/proc/stat")
	if err != nil || *got.CPUs != strings.Count(string(stat), "\ncpu") {
		t.Fatal("logical CPU count", err)
	}
	var delta [8]int64
	for _, line := range strings.Split(string(out), "\n") {
		if !strings.HasPrefix(line, "before ") && !strings.HasPrefix(line, "after ") {
			continue
		}
		var at string
		var values [8]int64
		n, err := fmt.Sscanf(line, "%s cpu %d %d %d %d %d %d %d %d", &at, &values[0], &values[1], &values[2],
			&values[3], &values[4], &values[5], &values[6], &values[7])
		if n != 9 || err != nil {
			t.Fatal("unexpected Linux tick format", n, err)
		}
		for i, v := range values {
			delta[i] = v - delta[i]
		}
	}
	busy := delta[0] + delta[1] + delta[2] + delta[5] + delta[6] + delta[7]
	want := 100 * float64(busy) / float64(busy+delta[3]+delta[4])
	if math.Abs(*got.CPUPercent-want) >= 0.010001 {
		t.Fatal("CPU accounting", *got.CPUPercent, want)
	}

	mem, err := os.ReadFile("/proc/meminfo")
	var total, available int64
	for _, line := range strings.Split(string(mem), "\n") {
		switch {
		case strings.HasPrefix(line, "MemTotal:"):
			fmt.Sscanf(line, "MemTotal: %d kB", &total)
		case strings.HasPrefix(line, "MemAvailable:"):
			fmt.Sscanf(line, "MemAvailable: %d kB", &available)
		}
	}
	// Available memory can fluctuate while other CI processes are active.
	if err != nil || *got.MemoryBytes != total*1024 || available <= 0 ||
		math.Abs(float64(*got.AvailableBytes-available*1024)) > float64(total*1024)/4 {
		t.Fatal("memory accounting", err)
	}
	count := 0
	for _, d := range got.Disks {
		var fs syscall.Statfs_t
		if syscall.Statfs(d.Mount, &fs) != nil || fs.Blocks == 0 {
			continue
		}
		size := int64(fs.Bsize)
		if int64(fs.Blocks)*size != d.TotalBytes {
			continue // transient/overmounted filesystem
		}
		used := int64(fs.Blocks-fs.Bfree) * size
		free := int64(fs.Bavail) * size
		// Reserved blocks do not count towards available space.
		if math.Abs(float64(used-d.UsedBytes)) < 64<<20 && math.Abs(float64(free-d.AvailableBytes)) < 64<<20 {
			count++
		}
		if count >= 2 {
			return
		}
	}
	t.Fatalf("only %d filesystems verified through statfs", count)
}
