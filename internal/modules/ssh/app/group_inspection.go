package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type inspectionGroup struct {
	group      api.NodeGroup
	bindings   []api.SSHBinding
	membership []byte
	manage     bool
}

func (s *Service) inspectionMembers(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (inspectionGroup, error) {
	var live inspectionGroup
	if s.InspectionGroup == nil {
		return live, access.ErrDenied
	}
	ctx = s.WithGrantReads(ctx, tx)
	g, err := s.InspectionGroup(ctx, tx, a, id)
	if err != nil {
		return live, err
	}
	if !g.Servers || g.Retired || g.ID != id || len(g.Members) == 0 || len(g.Members) > 32 {
		return live, access.ErrInvalid
	}
	live.group = g
	live.manage = s.BackgroundSpace(ctx, tx, a, "nodes.groups") == nil
	// Group members are returned in node ID order. Pin the group revision
	// as well as each SSH revision so restoring a prior set is not a replay.
	key := struct {
		Revision int64
		Targets  []api.SSHRef
	}{Revision: g.Revision}
	for _, m := range g.Members {
		n, b, err := s.metricAccess(ctx, tx, a, m.ID)
		if err != nil {
			return live, err
		}
		if n.Revision != m.Revision || b.NodeID != m.ID {
			return live, access.ErrConflict
		}
		live.manage = live.manage && s.Background(ctx, tx, a, "ssh.manage", nodes.Scope(n.Node)) == nil
		live.bindings = append(live.bindings, b)
		key.Targets = append(key.Targets, b.SSHRef)
	}
	live.membership, err = json.Marshal(key)
	return live, err
}

func (g inspectionGroup) view(ctx context.Context, tx *sql.Tx, space string) (api.SSHGroupInspection, error) {
	out := api.SSHGroupInspection{GroupID: g.group.ID, GroupRevision: g.group.Revision, CanManage: g.manage,
		Baselines: []api.SSHGroupBaseline{}, Reports: []api.SSHGroupReport{}}
	var pinned []byte
	err := tx.QueryRowContext(ctx, `SELECT version,membership,interval_minutes,next_at FROM ssh_group_baselines
 WHERE space_id=? AND group_id=? ORDER BY version DESC LIMIT 1`, space, g.group.ID).Scan(&out.Version, &pinned, &out.IntervalMinutes, &out.NextAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	if out.Version > 0 && !bytes.Equal(pinned, g.membership) {
		out.Stale, out.IntervalMinutes, out.NextAt = true, 0, 0
	}
	// Historical values and references require access to the exact original
	// membership. A changed binding must not inherit another machine's facts.
	rows, err := tx.QueryContext(ctx, `SELECT baseline FROM ssh_group_baselines WHERE space_id=? AND group_id=?
 AND membership=? ORDER BY version DESC LIMIT ?`, space, g.group.ID, g.membership, inspectionLimit+1)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var b api.SSHGroupBaseline
		if err := rows.Scan(&raw); err != nil {
			return out, err
		}
		if err := json.Unmarshal(raw, &b); err != nil {
			return out, err
		}
		out.Baselines = append(out.Baselines, b)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	rows, err = tx.QueryContext(ctx, `SELECT report FROM ssh_group_reports WHERE space_id=? AND group_id=?
 AND membership=? ORDER BY seq DESC LIMIT ?`, space, g.group.ID, g.membership, inspectionLimit)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var r api.SSHGroupReport
		if err := rows.Scan(&raw); err != nil {
			return out, err
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			return out, err
		}
		out.Reports = append(out.Reports, r)
	}
	return out, rows.Err()
}

func (s *Service) GroupInspection(ctx context.Context, in api.SSHGroupInspectionRequest) (api.SSHGroupInspection, error) {
	var out api.SSHGroupInspection
	err := s.Run(ctx, "ssh.group_inspection", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if in.GroupID == "" || in.GroupRevision <= 0 || !slices.Contains([]string{"view", "export", "record", "baseline", "schedule"}, in.Action) {
			return access.ErrInvalid
		}
		live, err := s.inspectionMembers(ctx, tx, a, in.GroupID)
		if err != nil {
			return err
		}
		if live.group.Revision != in.GroupRevision {
			return access.ErrConflict
		}
		out, err = live.view(ctx, tx, a.Space)
		if err != nil || in.Action == "view" {
			return err
		}
		if in.Action == "export" {
			// Re-read the exact report and its predecessors under today's
			// full group membership and SSH grants. An older report remains
			// tied to the baseline version at collection, not the latest.
			if in.ReportID == "" || in.ExpectedVersion < 0 || len(in.Targets) != 0 || len(in.Fields) != 0 ||
				in.IntervalMinutes != 0 || in.ExpectedIntervalMinutes != 0 || in.ReferenceID != "" {
				return access.ErrInvalid
			}
			index := slices.IndexFunc(out.Reports, func(r api.SSHGroupReport) bool { return r.ID == in.ReportID })
			if index < 0 || out.Reports[index].Version != in.ExpectedVersion {
				return access.ErrConflict
			}
			out.Reports = out.Reports[index:]
			out.Baselines = slices.DeleteFunc(out.Baselines, func(b api.SSHGroupBaseline) bool { return b.Version > in.ExpectedVersion })
			return s.Audit(ctx, tx, a, "ssh.group_inspection.export", in.GroupID+"."+in.ReportID)
		}
		if !live.manage {
			return access.ErrDenied
		}
		if in.ExpectedVersion != out.Version {
			return access.ErrConflict
		}
		now := s.Bus.Now().UnixMilli()
		switch in.Action {
		case "record":
			if len(in.Targets) != len(live.bindings) {
				return access.ErrInvalid
			}
			err = s.recordGroup(ctx, tx, a, live, out, in.Targets, now)
		case "baseline":
			if in.IntervalMinutes != 0 {
				return access.ErrInvalid
			}
			err = confirmGroup(ctx, tx, a, live, out, in, now)
		case "schedule":
			err = s.groupInterval(ctx, tx, a, live, out, in, now)
		}
		if err != nil {
			return err
		}
		if err = s.Audit(ctx, tx, a, "ssh.group_inspection."+in.Action, in.GroupID); err != nil {
			return err
		}
		out, err = live.view(ctx, tx, a.Space)
		return err
	})
	if err != nil {
		return api.SSHGroupInspection{}, err
	}
	return out, nil
}

func (s *Service) recordGroup(ctx context.Context, tx *sql.Tx, a access.Subject, g inspectionGroup, v api.SSHGroupInspection, targets []api.SSHInspectionTarget, now int64) error {
	report := api.SSHGroupReport{ID: rand.Text(), Version: v.Version, CreatedAt: now, Scheduled: targets == nil}
	for _, b := range g.bindings {
		detail := api.SSHDetail{Binding: b}
		if err := s.readSample(ctx, tx, a, &detail); err != nil {
			return err
		}
		c := detail.Collection
		maxAge := freshness.Milliseconds()
		if report.Scheduled {
			maxAge = inspectionCadence(0, v.IntervalMinutes)
		}
		missing := c == nil || c.Status == "running" || c.AttemptedAt <= 0 || c.AttemptedAt > now || now-c.AttemptedAt > maxAge
		if !missing && len(v.Reports) > 0 && slices.ContainsFunc(v.Reports[0].Items, func(item api.SSHGroupObservation) bool {
			return item.ServerID == b.NodeID && item.Collection.AttemptedAt >= c.AttemptedAt
		}) {
			missing = true
		}
		if report.Scheduled && missing {
			report.Items = append(report.Items, api.SSHGroupObservation{ServerID: b.NodeID, Collection: api.SSHCollection{Status: "unavailable"}})
			continue
		}
		if missing || targets != nil && !slices.ContainsFunc(targets, func(t api.SSHInspectionTarget) bool {
			return t.Target == b.SSHRef && t.AttemptedAt == c.AttemptedAt
		}) {
			return access.ErrConflict
		}
		item := api.SSHGroupObservation{ServerID: b.NodeID, Collection: *c}
		if c.Status == "ready" || c.Status == "partial" {
			item.Sample = factsOnly(detail.Sample, nil)
			if item.Sample != nil && (len(item.Sample.Disks) > 64 || slices.Contains(detail.Sample.Unavailable, "disks")) {
				item.Sample.Disks = []api.SSHDisk{}
			}
		}
		report.Items = append(report.Items, item)
	}
	raw, err := json.Marshal(report)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO ssh_group_reports(space_id,group_id,id,membership,report) VALUES(?,?,?,?,?)`,
		a.Space, g.group.ID, report.ID, g.membership, raw); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM ssh_group_reports WHERE seq IN (SELECT seq FROM ssh_group_reports
 WHERE space_id=? AND group_id=? ORDER BY seq DESC LIMIT -1 OFFSET ?)`, a.Space, g.group.ID, inspectionLimit)
	return err
}
