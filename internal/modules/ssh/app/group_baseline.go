package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func completeFacts(v *api.SSHServerSample, fields []string) bool {
	if v == nil || len(fields) == 0 || !baselineFields(api.SSHInspectionRequest{Action: "baseline", Fields: fields}) {
		return false
	}
	for _, field := range fields {
		if field == "system" && v.System == "" || field == "kernel" && v.Kernel == "" || field == "arch" && v.Arch == "" ||
			field == "cpuModel" && v.CPUModel == "" || field == "cpus" && v.CPUs == nil || field == "memoryBytes" && v.MemoryBytes == nil ||
			field == "swapBytes" && v.SwapBytes == nil || field == "cgroup" && v.Cgroup == "" || field == "docker" && v.Docker == "" ||
			field == "compose" && v.Compose == "" || field == "disks" && len(v.Disks) == 0 {
			return false
		}
	}
	return true
}

func confirmGroup(ctx context.Context, tx *sql.Tx, a access.Subject, g inspectionGroup, v api.SSHGroupInspection, in api.SSHGroupInspectionRequest, now int64) error {
	index := slices.IndexFunc(v.Reports, func(r api.SSHGroupReport) bool { return r.ID == in.ReportID })
	if index < 0 || v.Reports[index].Version != v.Version || v.IntervalMinutes != in.ExpectedIntervalMinutes {
		return access.ErrConflict
	}
	r := v.Reports[index]
	i := slices.IndexFunc(r.Items, func(row api.SSHGroupObservation) bool { return row.ServerID == in.ReferenceID })
	if i < 0 || !completeFacts(r.Items[i].Sample, in.Fields) {
		return access.ErrInvalid
	}
	b := api.SSHGroupBaseline{Version: v.Version + 1, ReferenceID: in.ReferenceID, ReportID: r.ID, Fields: in.Fields, ConfirmedAt: now,
		Sample: *factsOnly(r.Items[i].Sample, in.Fields)}
	data, err := json.Marshal(b)
	if err != nil {
		return err
	}
	actor, err := json.Marshal(a)
	if err != nil {
		return err
	}
	if v.IntervalMinutes > 0 {
		if err = tx.QueryRowContext(ctx, `SELECT actor FROM ssh_group_baselines WHERE space_id=? AND group_id=? AND version=?`,
			a.Space, g.group.ID, v.Version).Scan(&actor); err != nil {
			return err
		}
	}
	if v.Version > 0 {
		if _, err = tx.ExecContext(ctx, `UPDATE ssh_group_baselines SET next_at=0 WHERE space_id=? AND group_id=? AND version=?`,
			a.Space, g.group.ID, v.Version); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO ssh_group_baselines(space_id,group_id,version,membership,baseline,interval_minutes,next_at,actor)
 VALUES(?,?,?,?,?,?,?,?)`, a.Space, g.group.ID, b.Version, g.membership, data, v.IntervalMinutes, v.NextAt, actor)
	return err
}

func (s *Service) groupInterval(ctx context.Context, tx *sql.Tx, a access.Subject, g inspectionGroup, v api.SSHGroupInspection, in api.SSHGroupInspectionRequest, now int64) error {
	if v.Version == 0 || v.Stale || v.IntervalMinutes != in.ExpectedIntervalMinutes {
		return access.ErrConflict
	}
	if in.IntervalMinutes < 0 || in.IntervalMinutes > 10080 {
		return access.ErrInvalid
	}
	var next int64
	if in.IntervalMinutes > 0 {
		if err := s.groupMonitors(ctx, tx, a.Space, g, in.IntervalMinutes); err != nil {
			return err
		}
		next = now + int64(in.IntervalMinutes)*time.Minute.Milliseconds()
	}
	actor, err := json.Marshal(a)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE ssh_group_baselines SET interval_minutes=?,next_at=?,actor=?
 WHERE space_id=? AND group_id=? AND version=? AND membership=?`, in.IntervalMinutes, next, actor, a.Space, g.group.ID, v.Version, g.membership)
	return err
}

func (s *Service) groupMonitors(ctx context.Context, tx *sql.Tx, space string, g inspectionGroup, minutes int) error {
	for _, b := range g.bindings {
		p, err := metricSettings(ctx, tx, space, b.SSHRef)
		if err != nil {
			return err
		}
		if !p.Config.Enabled || p.Next == 0 || p.Config.IntervalSeconds > minutes*60 {
			return access.ErrConflict
		}
	}
	return nil
}
