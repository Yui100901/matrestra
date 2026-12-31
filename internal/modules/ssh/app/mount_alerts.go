package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ssh/metrics"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// The per-policy window is discarded on a failed sample, a maintenance
// window or a settings change. Open episodes survive gaps independently.
type mountWindow struct {
	At      int64
	Boot    string
	Entries map[string]mountReading
}

type mountReading struct {
	Identity string
	Total    int64
	Status   string
	Count    int
}

// Only the public event is projected to clients. Kernel identifiers are
// retained internally to recognize a replacement after a missed sample.
type mountEvent struct {
	api.SSHMetricEvent
	Boot     string `json:"boot,omitempty"`
	Identity string `json:"identity,omitempty"`
	Opening  string `json:"opening,omitempty"`
	seq      int64
}

func (w mountWindow) alerts(disks []api.SSHDisk) []api.SSHMountAlert {
	out := make([]api.SSHMountAlert, 0, len(disks))
	for _, disk := range disks {
		r, ok := w.Entries[disk.Mount]
		if !ok {
			r.Status = "unknown"
		}
		out = append(out, api.SSHMountAlert{Mount: disk.Mount, Status: r.Status, Count: r.Count})
	}
	return out
}

func openMounts(ctx context.Context, tx *sql.Tx, space, node string) (map[string]mountEvent, error) {
	rows, err := tx.QueryContext(ctx, `SELECT seq,event FROM ssh_metric_events
 WHERE space_id=? AND node_id=? AND closed_at=0 AND json_extract(CAST(event AS TEXT),'$.metric')='disk'`, space, node)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	open := map[string]mountEvent{}
	for rows.Next() {
		var raw []byte
		var item mountEvent
		if err := rows.Scan(&item.seq, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		open[item.Mount] = item
	}
	return open, rows.Err()
}

func (s *Service) recordMounts(ctx context.Context, tx *sql.Tx, space string, policy metricPolicy, point api.SSHMetricPoint, sample *api.SSHServerSample, ids metrics.Resources) error {
	v := policy.Config
	node := v.Target.NodeID
	if sample == nil || point.Status == "maintenance" || slices.Contains(sample.Unavailable, "disks") || ids.Boot == "" {
		_, err := tx.ExecContext(ctx, "UPDATE ssh_metric_policies SET mount_state=X'' WHERE space_id=? AND node_id=?", space, node)
		return err
	}
	open, err := openMounts(ctx, tx, space, node)
	if err != nil {
		return err
	}
	state, changes := advanceMounts(policy, point.At, sample.Disks, ids, open)
	// Mounts crossing a threshold in the same sample share a notice.
	// Preserve that grouping across restarts, even if they recover apart.
	var opening, recovery string
	var previous []string
	for _, change := range changes {
		if change.seq == 0 {
			if opening == "" {
				opening = change.ID
			}
			change.Opening = opening
		} else if change.Recovered != nil && change.Opening != "" {
			recovery = change.ID
			previous = append(previous, change.Opening)
		}
		raw, err := json.Marshal(change)
		if err != nil {
			return err
		}
		if change.seq == 0 {
			_, err = tx.ExecContext(ctx, "INSERT INTO ssh_metric_events(space_id,node_id,event) VALUES(?,?,?)", space, node, raw)
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE ssh_metric_events SET closed_at=?,event=? WHERE seq=? AND space_id=? AND node_id=?", point.At, raw, change.seq, space, node)
		}
		if err != nil {
			return err
		}
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE ssh_metric_policies SET mount_state=? WHERE space_id=? AND node_id=?", raw, space, node)
	if err != nil || s.NotifyMount == nil {
		return err
	}
	if opening != "" {
		if err = s.NotifyMount(ctx, tx, space, node, opening, nil); err != nil && !errors.Is(err, work.ErrUnavailable) {
			return err
		}
	}
	if recovery != "" {
		slices.Sort(previous)
		if err = s.NotifyMount(ctx, tx, space, node, recovery, slices.Compact(previous)); err != nil && !errors.Is(err, work.ErrUnavailable) {
			return err
		}
	}
	return nil
}

func advanceMounts(policy metricPolicy, now int64, disks []api.SSHDisk, ids metrics.Resources, open map[string]mountEvent) (mountWindow, []mountEvent) {
	v, previous := policy.Config, policy.Mounts
	state := mountWindow{At: now, Boot: ids.Boot, Entries: map[string]mountReading{}}
	continuous := previous.Boot == state.Boot && now > previous.At && now-previous.At <= int64(v.IntervalSeconds)*2000
	seen := make(map[string]int, len(disks))
	for _, d := range disks {
		seen[d.Mount]++
	}
	var changes []mountEvent
	for _, d := range disks {
		name := d.Mount
		key := ids.Mounts[name]
		// Read-only, ambiguous and unidentified filesystems cannot be
		// credited as an original disk's healthy replacement.
		if seen[name] != 1 || key == "" || d.TotalBytes <= 0 || d.UsedBytes < 0 || d.UsedBytes > d.TotalBytes {
			continue
		}
		e, active := open[name]
		if active && (e.Identity != key || e.Boot != state.Boot) {
			e.EndReason = "mount_changed"
			if e.Identity == "" || e.Boot == "" {
				e.EndReason = "identity_unknown"
			}
			changes = append(changes, e)
			active = false
		}
		last := previous.Entries[name]
		if !continuous || last.Identity != key || last.Total != d.TotalBytes {
			last = mountReading{}
		}
		r := mountReading{Identity: key, Total: d.TotalBytes, Status: "normal"}
		usage := float64(d.UsedBytes) * 100 / float64(d.TotalBytes)
		switch {
		case active && usage < float64(e.Limit.Low):
			r.Status, r.Count = "recovering", 1
			if last.Status == r.Status {
				r.Count += last.Count
			}
			if r.Count >= e.Consecutive {
				e.Recovered = &usage
				changes = append(changes, e)
				r.Status, r.Count = "normal", 0
			}
		case active:
			r.Status = "open"
		case usage > float64(v.Disk.High):
			r.Status, r.Count = "pending", 1
			if last.Status == r.Status {
				r.Count += last.Count
			}
			if r.Count >= v.Consecutive {
				changes = append(changes, mountEvent{Boot: state.Boot, Identity: key, SSHMetricEvent: api.SSHMetricEvent{
					ID: rand.Text(), Revision: v.Revision, Metric: "disk", Mount: name, Limit: v.Disk, Consecutive: v.Consecutive,
					OpenedAt: now, Triggered: usage,
				}})
				r.Status, r.Count = "open", 0
			}
		}
		state.Entries[name] = r
	}
	// Only a complete listing can establish absence. A missing identity on
	// an otherwise present path never closes the episode or counts as recovery.
	if len(state.Entries) != 0 {
		for name, e := range open {
			if _, present := ids.Mounts[name]; !present && seen[name] == 0 {
				e.EndReason = "unmounted"
				changes = append(changes, e)
			}
		}
	}
	return state, changes
}
