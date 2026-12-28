package metrics

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/api"
)

var installedVersion = regexp.MustCompile(`^[a-zA-Z0-9+_.:~-]{1,128}$`)

func parse(raw string) (*api.SSHServerSample, string) {
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	switch lines[0] {
	case "unsupported":
		return nil, "unsupported"
	case "linux":
	default:
		return nil, "invalid"
	}

	s := &api.SSHServerSample{Load: []float64{}, Disks: []api.SSHDisk{}, Unavailable: []string{}}
	values := map[string]string{}
	badDisk := false
	for i, line := range lines {
		if line == "mounts" {
			for _, row := range lines[i+1:] {
				if strings.HasPrefix(row, "Filesystem ") {
					continue
				}
				if d, ok := parseDisk(row); ok && len(s.Disks) < 1024 {
					s.Disks = append(s.Disks, d)
				} else {
					badDisk = true
				}
			}
			break
		}
		key, value, ok := strings.Cut(line, " ")
		if ok {
			values[key] = text(value, 512)
		}
	}
	s.Kernel, s.Arch = values["kernel"], values["arch"]
	s.System = strings.Trim(values["system"], "'\"")
	s.CPUModel = values["model"]
	if v, ok := decimal(values["uptime"]); ok {
		seconds := int64(v)
		s.UptimeSeconds = &seconds
	}
	if v, err := strconv.ParseUint(values["cpus"], 10, 31); err == nil && v > 0 {
		n := int(v)
		s.CPUs = &n
	}
	s.CPUPercent = utilization(values["before"], values["after"])
	if fields := strings.Fields(values["load"]); len(fields) == 3 {
		for _, f := range fields {
			v, ok := decimal(f)
			if !ok {
				s.Load = []float64{}
				break
			}
			s.Load = append(s.Load, v)
		}
	}
	s.MemoryBytes, s.AvailableBytes = kib(values["MemTotal:"]), kib(values["MemAvailable:"])
	s.SwapBytes = kib(values["SwapTotal:"])
	switch values["cgroup"] {
	case "cgroup2fs", "tmpfs", "cgroup":
		s.Cgroup = values["cgroup"]
	}
	if installedVersion.MatchString(values["docker"]) {
		s.Docker = values["docker"]
	}
	if installedVersion.MatchString(values["compose"]) {
		s.Compose = values["compose"]
	}
	if s.MemoryBytes != nil && *s.MemoryBytes == 0 {
		s.MemoryBytes = nil
	}
	if s.MemoryBytes != nil && s.AvailableBytes != nil && *s.AvailableBytes > *s.MemoryBytes {
		s.AvailableBytes = nil
	}
	missing := func(condition bool, key string) {
		if condition {
			s.Unavailable = append(s.Unavailable, key)
		}
	}
	missing(s.System == "", "system")
	missing(s.Kernel == "", "kernel")
	missing(s.Arch == "", "arch")
	missing(s.UptimeSeconds == nil, "uptime")
	missing(s.CPUModel == "", "model")
	missing(s.CPUs == nil, "cpus")
	missing(s.CPUPercent == nil, "utilization")
	missing(len(s.Load) == 0, "load")
	missing(s.MemoryBytes == nil, "memory")
	missing(s.AvailableBytes == nil, "available")
	if len(s.Unavailable) == 10 && len(s.Disks) == 0 {
		return nil, "invalid"
	}
	missing(len(s.Disks) == 0 || badDisk, "disks")
	if len(s.Unavailable) > 0 {
		return s, "partial"
	}
	return s, "ready"
}
