package metrics

import (
	"regexp"
	"strconv"
	"strings"
)

// Network counters are unsigned 64-bit integers. Subtract them before
// converting to floats so a small delta on a busy interface is preserved.
type Network struct {
	RXBytes uint64
	TXBytes uint64
	RX      *float64
	TX      *float64
}

type Resources struct {
	Network   map[string]Network
	Boot      string
	Mounts    map[string]string
	SwapTotal *int64
	SwapFree  *int64
	Partial   bool
}

var interfaceName = regexp.MustCompile(`^[a-zA-Z0-9_.:@-]{1,15}$`)
var bootID = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)
var mountID = regexp.MustCompile(`^([0-9]{1,12} [0-9]{1,12}:[0-9]{1,12}) (/[^[:space:]]{0,511})$`)
var mountEscapes = strings.NewReplacer(`\040`, " ", `\134`, `\`)

func resources(raw string) Resources {
	type counters struct {
		at     float64
		rx, tx uint64
	}
	var out Resources
	before := make(map[string]counters)
	out.Network = make(map[string]Network)
	out.Mounts = make(map[string]string)
	raw, _, _ = strings.Cut(raw, "\nmounts\n")
	for _, line := range strings.Split(raw, "\n") {
		key, rest, _ := strings.Cut(line, " ")
		switch key {
		case "boot":
			if bootID.MatchString(rest) {
				out.Boot = rest
			}
		case "mount_id":
			if fields := mountID.FindStringSubmatch(rest); fields != nil && len(out.Mounts) < 256 {
				name := mountEscapes.Replace(fields[2])
				if _, duplicate := out.Mounts[name]; duplicate {
					out.Mounts[name] = ""
				} else {
					out.Mounts[name] = fields[1]
				}
			}
		case "SwapTotal:":
			out.SwapTotal = kib(rest)
		case "SwapFree:":
			out.SwapFree = kib(rest)
		case "net_before", "net_after":
			fields := strings.Fields(rest)
			if len(fields) != 4 || !interfaceName.MatchString(fields[1]) {
				out.Partial = true
				continue
			}
			at, valid := decimal(fields[0])
			name := fields[1]
			rx, rxErr := strconv.ParseUint(fields[2], 10, 64)
			tx, txErr := strconv.ParseUint(fields[3], 10, 64)
			if !valid || rxErr != nil || txErr != nil {
				out.Partial = true
				continue
			}
			if key == "net_before" {
				if len(before) >= 64 {
					out.Partial = true
					continue
				}
				before[name] = counters{at, rx, tx}
				continue
			}
			if len(out.Network) >= 64 {
				out.Partial = true
				continue
			}
			v := Network{RXBytes: rx, TXBytes: tx}
			prev, ok := before[name]
			if dt := at - prev.at; ok && dt >= 0.5 && dt <= 12 && rx >= prev.rx && tx >= prev.tx {
				in, sent := float64(rx-prev.rx)/dt, float64(tx-prev.tx)/dt
				v.RX, v.TX = &in, &sent
			} else {
				out.Partial = true
			}
			out.Network[name] = v
		}
	}
	if out.SwapTotal == nil || out.SwapFree == nil || *out.SwapFree > *out.SwapTotal {
		out.SwapTotal, out.SwapFree = nil, nil
	}
	return out
}
