package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Read an authorized inventory and the space's bindings once. This is a
// historical status only. Never contact hosts or resolve credentials here.
func (s *Service) Statuses(ctx context.Context) ([]api.SSHStatus, error) {
	out := []api.SSHStatus{}
	err := s.Run(ctx, "ssh.statuses", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		read, err := s.ScopeFilter(ctx, tx, "nodes.read")
		if err != nil {
			return err
		}
		see, err := s.ScopeFilter(ctx, tx, "ssh.read")
		if err != nil {
			return err
		}
		collect, err := s.ScopeFilter(ctx, tx, "ssh.collect")
		if errors.Is(err, access.ErrDenied) {
			collect = func(api.Scope) bool { return false }
		} else if err != nil {
			return err
		}
		probe, err := s.ScopeFilter(ctx, tx, "ssh.probe")
		if err == nil {
			err = s.Check(ctx, tx, "vault.use")
		}
		if errors.Is(err, access.ErrDenied) {
			probe = func(api.Scope) bool { return false }
		} else if err != nil {
			return err
		}
		list, err := s.Inventory(ctx, tx, a.Space)
		if err != nil {
			return err
		}
		index := map[string]int{}
		show := map[string]bool{}
		check := map[string]bool{}
		for _, n := range list {
			if n.Kind != "server" || !read(nodes.Scope(n)) || !see(nodes.Scope(n)) {
				continue
			}
			index[n.ID] = len(out)
			show[n.ID] = collect(nodes.Scope(n))
			check[n.ID] = probe(nodes.Scope(n))
			out = append(out, api.SSHStatus{NodeID: n.ID, NodeRevision: n.Revision, State: "unconfigured"})
		}
		if len(out) == 0 {
			return nil
		}
		monitor, err := monitorPolicy(ctx, tx, a.Space)
		if err != nil {
			return err
		}
		current, err := s.Vault.ConnectionVersions(ctx, tx, a.Space, "")
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT b.node_id,b.binding,b.probe_status,b.probed_at,b.collection_status,b.attempted_at,b.sampled_at,b.sample,
 b.metric_interface,p.config,coalesce(p.next_at,0),
 (SELECT m.resources FROM ssh_metric_samples m WHERE m.space_id=b.space_id AND m.node_id=b.node_id AND m.observed_at=b.sampled_at ORDER BY m.seq DESC LIMIT 1)
 FROM ssh_bindings b LEFT JOIN ssh_metric_policies p ON p.space_id=b.space_id AND p.node_id=b.node_id WHERE b.space_id=?`, a.Space)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, status, selected string
			var data, sample, config, extra []byte
			var at, next int64
			var c api.SSHCollection
			if err := rows.Scan(&id, &data, &status, &at, &c.Status, &c.AttemptedAt, &c.SampledAt, &sample, &selected, &config, &next, &extra); err != nil {
				return err
			}
			i, ok := index[id]
			if !ok {
				continue
			}
			var b api.SSHBinding
			if err := json.Unmarshal(data, &b); err != nil {
				return err
			}
			if b.NodeID != id || b.NodeRevision != out[i].NodeRevision {
				out[i].State = "stale"
				continue
			}
			if current[b.CredentialID] != b.Version {
				out[i].State = "credential_expired"
				if b.State == "changed" {
					out[i].State = "changed"
				}
				continue
			}
			out[i].State, out[i].ProbeStatus, out[i].ProbedAt = b.State, status, at
			out[i].Login, out[i].Address = b.User, b.Address
			trusted := b.State == "trusted" && b.Trusted == b.Observed && b.Trusted.Fingerprint != ""
			// A revision for an explicit request only. Probe rechecks the
			// actor's endpoint-specific reference before opening a connection.
			if check[id] && trusted {
				out[i].ProbeRevision = b.Revision
			}
			if show[id] && trusted {
				out[i].Collection = s.summary(c)
				var policy api.SSHMetricsSettings
				if len(config) != 0 && (json.Unmarshal(config, &policy) != nil || policy.Target != b.SSHRef) {
					continue
				}
				out[i].Monitor = monitorStatus(policy, next, out[i].Collection, s.Bus.Now().UnixMilli())
				if policy.Enabled && !monitor.Enabled {
					out[i].Monitor = "suspended"
				}
				if c.SampledAt != 0 {
					var v api.SSHServerSample
					if err := json.Unmarshal(sample, &v); err != nil {
						return err
					}
					out[i].Usage = usage(v)
					for _, disk := range v.Disks {
						if disk.Mount == "/" && disk.TotalBytes > 0 && disk.UsedBytes >= 0 && disk.UsedBytes <= disk.TotalBytes {
							n := float64(disk.UsedBytes) * 100 / float64(disk.TotalBytes)
							out[i].RootDisk = &n
							break
						}
					}
					var r resources
					if len(extra) != 0 {
						if err = json.Unmarshal(extra, &r); err != nil {
							return err
						}
					}
					out[i].Interface = preferredInterface(r.Network, selected)
					net := r.Network[out[i].Interface]
					out[i].RX, out[i].TX = net.RX, net.TX
				}
			}
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func monitorStatus(policy api.SSHMetricsSettings, next int64, c *api.SSHCollection, now int64) string {
	switch {
	case !policy.Enabled:
		return "manual"
	case next <= 0:
		return "paused"
	case c == nil:
		return "waiting"
	case c.Status == "running":
		return "running"
	case c.Status != "ready" && c.Status != "partial":
		return "failed"
	case c.SampledAt == 0:
		return "waiting"
	case c.SampledAt+2*int64(policy.IntervalSeconds)*time.Second.Milliseconds() < now:
		return "stale"
	default:
		return c.Status
	}
}

// Disk reports the busiest mount. Exclude pseudo filesystems without a
// reported size and leave unavailable counters unset, never a synthetic zero.
func usage(v api.SSHServerSample) *api.ServerUsage {
	u := &api.ServerUsage{CPU: v.CPUPercent}
	if v.MemoryBytes != nil && v.AvailableBytes != nil && *v.MemoryBytes > 0 && *v.AvailableBytes >= 0 && *v.AvailableBytes <= *v.MemoryBytes {
		n := float64(*v.MemoryBytes-*v.AvailableBytes) * 100 / float64(*v.MemoryBytes)
		u.Memory = &n
	}
	for _, d := range v.Disks {
		if d.TotalBytes > 0 && d.UsedBytes >= 0 && d.UsedBytes <= d.TotalBytes {
			n := float64(d.UsedBytes) * 100 / float64(d.TotalBytes)
			if u.Disk == nil || n > *u.Disk {
				u.Disk = &n
			}
		}
	}
	return u
}
