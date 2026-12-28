package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const inspectionLimit = 12

func readInspections(ctx context.Context, tx *sql.Tx, space, node string) (api.SSHInspections, error) {
	out := api.SSHInspections{History: []api.SSHInspectionSnapshot{}}
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT state FROM ssh_inspections WHERE space_id=? AND node_id=?", space, node).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(raw, &out)
	return out, err
}

func saveInspections(ctx context.Context, tx *sql.Tx, space, node string, v api.SSHInspections) error {
	v.Revision++
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO ssh_inspections(space_id,node_id,state) VALUES(?,?,?)
      ON CONFLICT(space_id,node_id) DO UPDATE SET state=excluded.state`, space, node, raw)
	return err
}

func maintenanceActive(m *api.SSHMaintenance, at int64) bool {
	return m != nil && m.EndedAt == 0 && m.StartsAt <= at && at < m.EndsAt
}

func recordInspection(v *api.SSHInspections, snapshot api.SSHInspectionSnapshot) {
	if snapshot.Collection.Status != "ready" && snapshot.Collection.Status != "partial" {
		// The latest successful sample stays in the live view. A failed
		// inspection never reports those old readings as a new measurement.
		snapshot.Sample = nil
	}
	if v.Baseline != nil {
		snapshot.BaselineID = v.Baseline.ID
		snapshot.Baseline = v.Baseline.Sample
	}
	v.History = append([]api.SSHInspectionSnapshot{snapshot}, v.History[:min(len(v.History), inspectionLimit-1)]...)
}

func (s *Service) scheduleInspection(ctx context.Context, tx *sql.Tx, task attempt, at int64, c api.SSHCollection, sample *api.SSHServerSample) (bool, error) {
	space, node := task.actor.Space, task.target.Binding.NodeID
	v, err := readInspections(ctx, tx, space, node)
	if err != nil {
		return false, err
	}
	muted := maintenanceActive(v.Maintenance, at)
	if task.job == nil || v.IntervalHours == 0 || v.NextAt > at {
		return muted, nil
	}
	recordInspection(&v, api.SSHInspectionSnapshot{ID: rand.Text(), CreatedAt: at, Scheduled: true, Collection: *s.summary(c), Sample: sample})
	v.NextAt = at + int64(v.IntervalHours)*time.Hour.Milliseconds()
	return muted, saveInspections(ctx, tx, space, node, v)
}

func validateInspection(in api.SSHInspectionRequest, now int64) bool {
	if len(in.Targets) == 0 || len(in.Targets) > 32 {
		return false
	}
	switch in.Action {
	case "record", "baseline", "clear_baseline", "end":
	case "schedule":
		if in.IntervalHours < 0 || in.IntervalHours > 24*365 {
			return false
		}
	case "maintenance":
		if in.StartsAt <= 0 || in.StartsAt >= in.EndsAt || in.EndsAt <= now || in.Reason == "" || utf8.RuneCountInString(in.Reason) > 160 || strings.IndexFunc(in.Reason, unicode.IsControl) != -1 {
			return false
		}
	default:
		return false
	}
	seen := map[string]bool{}
	for _, t := range in.Targets {
		if t.Target.NodeID == "" || seen[t.Target.NodeID] || in.Action == "baseline" && t.SnapshotID == "" || in.Action == "record" && t.AttemptedAt == 0 {
			return false
		}
		seen[t.Target.NodeID] = true
	}
	return true
}

// The server resolves every target, reading and baseline under one lock.
// Clients can select an existing sample, never supply its values.
func (s *Service) Inspection(ctx context.Context, in api.SSHInspectionRequest) (api.SSHInspectionResult, error) {
	in.Reason = strings.TrimSpace(in.Reason)
	id := rand.Text()
	err := s.Run(ctx, "ssh.inspection", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		now := s.Bus.Now().UnixMilli()
		if !validateInspection(in, now) {
			return access.ErrInvalid
		}
		for _, t := range in.Targets {
			node := t.Target.NodeID
			n, b, err := s.load(ctx, tx, a, node, "ssh.collect")
			if err != nil {
				return err
			}
			if in.Action != "record" {
				if err := s.Background(ctx, tx, a, "ssh.manage", nodes.Scope(n.Node)); err != nil {
					return err
				}
			}
			if b.SSHRef != t.Target || b.State != "trusted" || b.Trusted != b.Observed || b.Trusted.Fingerprint == "" {
				return access.ErrConflict
			}
			versions, err := s.Vault.ConnectionVersions(ctx, tx, a.Space, b.CredentialID)
			if err != nil {
				return err
			}
			if versions[b.CredentialID] != b.Version {
				return access.ErrConflict
			}
			v, err := readInspections(ctx, tx, a.Space, node)
			if err != nil {
				return err
			}
			if v.Revision != t.Revision {
				return access.ErrConflict
			}
			switch in.Action {
			case "record":
				d := api.SSHDetail{Binding: b}
				if err := s.readSample(ctx, tx, a, &d); err != nil {
					return err
				}
				c := d.Collection
				if c == nil || c.AttemptedAt != t.AttemptedAt || c.Status == "running" || now-c.AttemptedAt > freshness.Milliseconds() {
					return access.ErrConflict
				}
				if slices.ContainsFunc(v.History, func(item api.SSHInspectionSnapshot) bool { return item.Collection.AttemptedAt == c.AttemptedAt }) {
					return access.ErrConflict
				}
				recordInspection(&v, api.SSHInspectionSnapshot{ID: id, CreatedAt: now, Collection: *c, Sample: d.Sample})
			case "baseline":
				idx := slices.IndexFunc(v.History, func(item api.SSHInspectionSnapshot) bool { return item.ID == t.SnapshotID })
				if idx < 0 || v.History[idx].Sample == nil {
					return access.ErrConflict
				}
				snap := v.History[idx]
				snap.Baseline = nil
				snap.BaselineID = ""
				v.Baseline = &snap
			case "clear_baseline":
				if v.Baseline == nil {
					return access.ErrConflict
				}
				v.Baseline = nil
			case "maintenance":
				if m := v.Maintenance; m != nil && m.EndedAt == 0 && m.EndsAt > now {
					return access.ErrConflict
				}
				v.Maintenance = &api.SSHMaintenance{ID: id, StartsAt: in.StartsAt, EndsAt: in.EndsAt, Reason: in.Reason}
			case "end":
				if m := v.Maintenance; m == nil || m.EndedAt != 0 || m.EndsAt <= now {
					return access.ErrConflict
				}
				v.Maintenance.EndedAt = now
			case "schedule":
				v.IntervalHours = in.IntervalHours
				v.NextAt = 0
				if in.IntervalHours > 0 {
					policy, err := metricSettings(ctx, tx, a.Space, t.Target)
					if err != nil {
						return err
					}
					if !policy.Config.Enabled || policy.Next == 0 {
						return access.ErrConflict
					}
					v.NextAt = now
				}
			}
			if err := saveInspections(ctx, tx, a.Space, node, v); err != nil {
				return err
			}
			if err := s.Audit(ctx, tx, a, "ssh.inspection."+in.Action, node); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return api.SSHInspectionResult{}, err
	}
	return api.SSHInspectionResult{ID: id, Count: len(in.Targets)}, nil
}
