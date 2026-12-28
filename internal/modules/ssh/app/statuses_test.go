package app

import (
	"github.com/Yui100901/matrestra/api"
	"testing"
)

func TestServerResourceUsage(t *testing.T) {
	memory, available := int64(100), int64(30)
	v := usage(api.SSHServerSample{MemoryBytes: &memory, AvailableBytes: &available, Disks: []api.SSHDisk{{TotalBytes: 0}, {TotalBytes: 100, UsedBytes: 80}, {TotalBytes: 100, UsedBytes: 50}}})
	if v.CPU != nil || *v.Memory != 70 || *v.Disk != 80 {
		t.Fatal(v)
	}
	if v := usage(api.SSHServerSample{}); v.CPU != nil || v.Memory != nil || v.Disk != nil {
		t.Fatal("missing counters shown as zero")
	}
}
