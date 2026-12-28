package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ssh/metrics"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// A day at the minimum 30s interval requires 2880 samples. Allow extra
// manual probes, but keep the size of history independent of request rate.
const historyLimit = 3200

type resources struct {
	metrics.Resources
	Disks []api.SSHDisk
}

func historyDetails(sample *api.SSHServerSample, extra metrics.Resources) resources {
	v := resources{Resources: extra}
	if sample == nil {
		return resources{}
	}
	// df may list thousands of temporary filesystems. Keep a bounded set
	// for long-term history and retain the full list in the live sample.
	names := 0
	v.Mounts = map[string]string{}
	for _, disk := range sample.Disks {
		if len(disk.Mount) > 512 || names+len(disk.Mount) > 4096 || len(v.Disks) >= 64 {
			v.Partial = true
			continue
		}
		names += len(disk.Mount)
		v.Disks = append(v.Disks, disk)
		if mount := extra.Mounts[disk.Mount]; mount != "" {
			v.Mounts[disk.Mount] = mount
		}
	}
	return v
}

func (s *Service) History(ctx context.Context, in api.SSHHistoryRequest) (api.SSHHistory, error) {
	var out api.SSHHistory
	err := s.LocalRead(ctx, "ssh.history", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if !slices.Contains([]int{0, 1, 6, 24}, in.Hours) || in.Until < 0 || in.Until > 253402300799999 || len(in.Mount) > 512 ||
			in.Mount != "" && !strings.HasPrefix(in.Mount, "/") || len(in.Interface) > 15 ||
			strings.IndexFunc(in.Mount+in.Interface, unicode.IsControl) >= 0 {
			return access.ErrInvalid
		}
		_, b, err := s.metricAccess(ctx, tx, a, in.Target.NodeID)
		if err != nil {
			return err
		}
		if b.SSHRef != in.Target {
			return access.ErrConflict
		}
		now := s.Bus.Now().UnixMilli()
		out, err = readHistory(ctx, tx, a.Space, in, now)
		return err
	})
	if err != nil {
		return api.SSHHistory{}, err
	}
	return out, nil
}

func readHistory(ctx context.Context, tx *sql.Tx, space string, in api.SSHHistoryRequest, now int64) (api.SSHHistory, error) {
	out := api.SSHHistory{Points: []api.SSHHistoryPoint{}, Mounts: []string{}, Interfaces: []string{}, Interface: in.Interface}
	policy, err := monitorPolicy(ctx, tx, space)
	if err != nil {
		return out, err
	}
	cutoff := historyCutoff(time.UnixMilli(now), policy.RetentionDays)
	if in.Until > 0 {
		now = min(now, in.Until)
	}
	limit, start := pointLimit, int64(0)
	if in.Hours > 0 {
		limit, start = historyLimit, now-int64(in.Hours)*time.Hour.Milliseconds()
	}
	rows, err := tx.QueryContext(ctx, `SELECT sample,resources FROM ssh_metric_samples
 WHERE space_id=? AND node_id=? AND observed_at BETWEEN ? AND ? ORDER BY observed_at DESC,seq DESC LIMIT ?`,
		space, in.Target.NodeID, max(start, cutoff), now, limit)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	mounts, interfaces := map[string]bool{}, map[string]bool{}
	var newerBoot, newerMount string
	for rows.Next() {
		var raw, detail []byte
		if err := rows.Scan(&raw, &detail); err != nil {
			return out, err
		}
		var p api.SSHMetricPoint
		if err := json.Unmarshal(raw, &p); err != nil {
			return out, err
		}
		var r resources
		if len(detail) > 0 {
			if err := json.Unmarshal(detail, &r); err != nil {
				return out, err
			}
		}
		out.Partial = out.Partial || r.Partial
		for _, disk := range r.Disks {
			if len(mounts) < 1024 {
				mounts[disk.Mount] = true
			} else if !mounts[disk.Mount] {
				out.Partial = true
			}
		}
		// Pick one interface from the newest sample containing counters.
		// A missing interface is a gap, never a switch to another NIC.
		if out.Interface == "" && len(r.Network) > 0 {
			out.Interface = preferredInterface(r.Network, "")
		}
		for name := range r.Network {
			if len(interfaces) < 256 {
				interfaces[name] = true
			} else if !interfaces[name] {
				out.Partial = true
			}
		}
		if len(out.Points) == 0 {
			out.SwapTotal, out.SwapFree = r.SwapTotal, r.SwapFree
			if v, ok := r.Network[out.Interface]; ok {
				out.RXBytes, out.TXBytes = strconv.FormatUint(v.RXBytes, 10), strconv.FormatUint(v.TXBytes, 10)
			}
		}
		point := historyPoint(p, r, in.Mount, out.Interface)
		// Results are scanned newest first. A point is continuous only if
		// its predecessor was the same writable filesystem on the same boot.
		identity := r.Mounts[in.Mount]
		if n := len(out.Points); n > 0 && point.Disk != nil && identity != "" && r.Boot != "" {
			newer := &out.Points[n-1]
			newer.Continuous = newer.Disk != nil && newerBoot == r.Boot && newerMount == identity &&
				newer.At > point.At && newer.Disk.TotalBytes == point.Disk.TotalBytes
		}
		newerBoot, newerMount = r.Boot, identity
		out.Points = append(out.Points, point)
	}
	out.LimitReached = len(out.Points) == historyLimit
	out.Mounts = append(out.Mounts, slices.Sorted(maps.Keys(mounts))...)
	out.Interfaces = append(out.Interfaces, slices.Sorted(maps.Keys(interfaces))...)
	slices.Reverse(out.Points)
	return out, rows.Err()
}

func historyPoint(p api.SSHMetricPoint, r resources, mount, network string) api.SSHHistoryPoint {
	net := r.Network[network]
	row := api.SSHHistoryPoint{SSHMetricPoint: p, RX: net.RX, TX: net.TX}
	if mount == "" || p.Usage == nil {
		return row
	}
	u := *p.Usage
	row.Usage = &u
	if p.Mount != mount {
		row.Mount, u.Disk = "", nil
	}
	for _, disk := range r.Disks {
		if disk.Mount == mount && disk.TotalBytes > 0 {
			pct := float64(disk.UsedBytes) * 100 / float64(disk.TotalBytes)
			row.Disk, row.Mount, u.Disk = &disk, mount, &pct
			break
		}
	}
	return row
}
