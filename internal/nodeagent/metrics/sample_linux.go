package metrics

import (
	"bufio"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

var errCounter = errors.New("counter unavailable")

func cpu() (counters, error) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return counters{}, err
	}
	defer f.Close()
	line, err := bufio.NewReader(io.LimitReader(f, 1024)).ReadString('\n')
	if err != nil {
		return counters{}, errCounter
	}
	return parseCPU(line)
}

func parseCPU(line string) (counters, error) {
	fields := strings.Fields(line)
	if len(fields) < 9 || fields[0] != "cpu" {
		return counters{}, errCounter
	}
	var result counters
	// Linux guest and guest_nice are already counted in user and nice.
	for i, raw := range fields[1:9] {
		v, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || result.total+v < result.total {
			return counters{}, errCounter
		}
		result.total += v
		if i == 3 || i == 4 {
			result.idle += v
		}
	}
	return result, nil
}

func memory() Value {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return missing(err)
	}
	defer f.Close()
	return parseMemory(io.LimitReader(f, 64<<10))
}

func parseMemory(r io.Reader) Value {
	var total, available uint64
	var found bool
	lines := bufio.NewScanner(r)
	for lines.Scan() {
		parts := strings.Fields(lines.Text())
		if len(parts) != 3 || parts[2] != "kB" {
			continue
		}
		v, err := strconv.ParseUint(parts[1], 10, 64)
		if err != nil {
			continue
		}
		switch parts[0] {
		case "MemTotal:":
			total = v
		case "MemAvailable:":
			available, found = v, true
		}
	}
	if !found || lines.Err() != nil || total == 0 {
		return missing(lines.Err())
	}
	return used(total, available)
}

func disk() Value {
	var stat unix.Statfs_t
	if err := unix.Statfs("/", &stat); err != nil {
		return missing(err)
	}
	return used(stat.Blocks, stat.Bfree)
}
