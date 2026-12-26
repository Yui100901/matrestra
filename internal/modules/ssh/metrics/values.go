package metrics

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
)

func text(value string, limit int) string {
	v := strings.TrimSpace(value)
	if len(v) > limit || !utf8.ValidString(v) || strings.IndexFunc(v, unicode.IsControl) >= 0 {
		return ""
	}
	return v
}

func decimal(raw string) (float64, bool) {
	v, err := strconv.ParseFloat(raw, 64)
	return v, err == nil && v >= 0 && v < 1<<53
}

func kib(raw string) *int64 {
	n, err := strconv.ParseUint(raw, 10, 53)
	if err != nil {
		return nil
	}
	bytes := int64(n) * 1024
	return &bytes
}

// Only the first eight Linux accounting fields contribute. guest and
// guest_nice are already included in user and nice. iowait counts as idle.
func utilization(before, after string) *float64 {
	a, b := strings.Fields(before), strings.Fields(after)
	if len(a) < 9 || len(b) < 9 || a[0] != "cpu" || b[0] != "cpu" {
		return nil
	}
	var total, idle uint64
	for i := 1; i <= 8; i++ {
		p, err := strconv.ParseUint(a[i], 10, 61)
		q, err2 := strconv.ParseUint(b[i], 10, 61)
		if err != nil || err2 != nil || q < p {
			return nil
		}
		total += q - p
		if i == 4 || i == 5 {
			idle += q - p
		}
	}
	if total == 0 {
		return nil
	}
	v := math.Trunc(10000*float64(total-idle)/float64(total)) / 100
	return &v
}

// df -Pk reports available blocks independently of used blocks (e.g.
// reserved space). Device and mount names can both contain spaces.
var diskLine = regexp.MustCompile(`^.+?[[:space:]]+([0-9]+)[[:space:]]+([0-9]+)[[:space:]]+([0-9]+)[[:space:]]+[0-9]+%[[:space:]]+(/.*)$`)

func parseDisk(line string) (api.SSHDisk, bool) {
	row := diskLine.FindStringSubmatch(line)
	if row == nil {
		return api.SSHDisk{}, false
	}
	total, used, avail := kib(row[1]), kib(row[2]), kib(row[3])
	mount := text(row[4], 4096)
	if mount == "" || total == nil || *total == 0 || used == nil || avail == nil ||
		*used > *total || *avail > *total {
		return api.SSHDisk{}, false
	}
	return api.SSHDisk{Mount: mount, TotalBytes: *total, UsedBytes: *used, AvailableBytes: *avail}, true
}
