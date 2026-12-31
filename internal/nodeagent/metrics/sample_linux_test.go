package metrics

import (
	"strings"
	"testing"
	"time"
)

func TestLinuxSnapshot(t *testing.T) {
	v, err := parseCPU("cpu 20 1 4 50 5 1 2 0 20 1")
	if err != nil || v.total != 83 || v.idle != 55 {
		t.Fatal(v, err)
	}
	for _, bad := range []string{"cpu0 1 2 3 4 5 6 7 8", "cpu 1 2 3", "cpu 1 2 3 4 5 6 7 -2"} {
		if _, err := parseCPU(bad); err == nil {
			t.Fatal("invalid cpu accepted")
		}
	}
	if parseMemory(strings.NewReader("MemTotal: 100 kB\nMemFree: 30 kB")).Status != "unavailable" || parseMemory(strings.NewReader("MemTotal: 100 kB\nMemAvailable: 30 kB")).Percent != 70 {
		t.Fatal("memory")
	}
	start := time.Now()
	s, err := Read(t.Context())
	if err != nil || s.At < start.UnixMilli() {
		t.Fatal("sample", err)
	}
	for _, v := range []Value{s.CPU, s.Memory, s.Disk} {
		if v.Status == "ok" && (v.Percent < 0 || v.Percent > 100) {
			t.Fatal("percentage")
		}
	}
	t.Logf("elapsed=%s CPU=%v memory=%v disk=%v", time.Since(start), s.CPU, s.Memory, s.Disk)
}
