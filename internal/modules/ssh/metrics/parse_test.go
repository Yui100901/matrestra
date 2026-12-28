package metrics

import (
	"io"
	"strings"
	"testing"
)

const example = `linux
before cpu  30 1 5 50 5 3 4 2 0 0
kernel 6.5.2-fixture
arch arm64
system "Example OS 22.04"
model Example 8 core processor
cpus 8
uptime 90060.02
load 0.00 2.35 3.2
MemTotal: 16777216
MemAvailable: 4194304
after cpu  40 2 10 115 15 6 8 4 9 1
mounts
Filesystem 1024-blocks Used Available Capacity Mounted on
/root volume  8388608 4096 8384000 1% /
/dev/large  8589934592 4294967296 4294967296 50% /srv/build area
tmpfs 1024 0 1024 0% /run`

func TestLinuxSample(t *testing.T) {
	s, state := parse(example)
	if state != "ready" || s.System != "Example OS 22.04" || s.Kernel != "6.5.2-fixture" || s.Arch != "arm64" ||
		*s.CPUs != 8 || *s.UptimeSeconds != 90060 || *s.CPUPercent != 25 || s.Load[0] != 0 || s.Load[2] != 3.2 ||
		*s.MemoryBytes != 16<<30 || *s.AvailableBytes != 4<<30 || len(s.Disks) != 3 ||
		s.Disks[0].AvailableBytes != 8384000*1024 || s.Disks[1].TotalBytes != 8<<40 ||
		s.Disks[1].Mount != "/srv/build area" || s.Disks[2].UsedBytes != 0 {
		t.Fatal("incorrect accounting", state, s)
	}
}

func TestInspectionFacts(t *testing.T) {
	s, _ := parse("linux\nkernel 6.8\nSwapTotal: 0\ncgroup cgroup2fs\ndocker 5:28.4.0-1~debian.12\ncompose 2.40.1\nmounts\n")
	if s.SwapBytes == nil || *s.SwapBytes != 0 || s.Docker != "5:28.4.0-1~debian.12" || s.Compose != "2.40.1" || s.Cgroup != "cgroup2fs" {
		t.Fatal("missing installed facts", s)
	}
	s, _ = parse("linux\nkernel 6.8\nSwapTotal: -1\ncgroup invalid\ndocker unexpected output\ncompose a/b\nmounts\n")
	if s.SwapBytes != nil || s.Docker != "" || s.Cgroup != "" || s.Compose != "" {
		t.Fatal("accepted malformed package data", s)
	}
}

func TestMissingOrBrokenReadings(t *testing.T) {
	for _, bad := range []string{"", "windows", "linux\nmounts\ninvalid", "linux\nload NaN 1 0", "linux\nMemAvailable: -1"} {
		if s, state := parse(bad); state != "invalid" || s != nil {
			t.Fatal("malformed input", s, state)
		}
	}
	if s, state := parse("unsupported"); state != "unsupported" || s != nil {
		t.Fatal("unsupported platform")
	}
	s, state := parse("linux\nbefore cpu 1 2 3 4 5 6 7 8\nafter cpu 1 2 3 4 5 6 7 8\nMemTotal: 1\nMemAvailable: 2\nuptime 0\nload +Inf 2 0\nmounts\ndev 3 2 1 67% /\ndisk_error")
	if state != "partial" || s.CPUPercent != nil || s.AvailableBytes != nil || *s.MemoryBytes != 1024 || *s.UptimeSeconds != 0 ||
		len(s.Load) != 0 || len(s.Unavailable) != 9 || len(s.Disks) != 1 {
		t.Fatal("a missing value became zero or erased a valid field", state, s)
	}
	if utilization("cpu 9 0 0 0 0 0 0 0", "cpu 8 1 1 1 1 1 1 1") != nil {
		t.Fatal("counter reset accepted")
	}
	var w bounded
	if n, err := io.Copy(&w, strings.NewReader(strings.Repeat("x", 2*maxOutput))); err != nil || n != 2*maxOutput || w.buf.Len() != maxOutput || !w.full {
		t.Fatal("unbounded peer output", n, err)
	}
}
