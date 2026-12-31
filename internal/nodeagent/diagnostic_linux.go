package nodeagent

import (
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

func uptimeSeconds() (int64, bool) {
	raw, err := readFile("/proc/uptime", 256)
	whole, _, ok := strings.Cut(string(raw), ".")
	n, e := strconv.ParseInt(whole, 10, 64)
	return n, err == nil && ok && e == nil && n >= 0
}

func kernelVersion() string {
	var info unix.Utsname
	if unix.Uname(&info) != nil {
		return ""
	}
	// Strip the distribution, build and any administrator-provided suffix.
	v := unix.ByteSliceToString(info.Release[:])
	if i := strings.IndexFunc(v, func(r rune) bool { return (r < '0' || r > '9') && r != '.' }); i >= 0 {
		v = v[:i]
	}
	return v
}
