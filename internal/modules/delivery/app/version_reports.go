package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type currentVersion struct {
	target api.DeployTarget
	active *api.ActivatedRelease
}

type versionViews map[string]*currentVersion

// Resolve grants using today's binding, never the account that ran the
// check. A rebind to a different server or environment hides the old row.
func (s *Service) versionView(ctx context.Context, tx *sql.Tx, a access.Subject, scope api.VersionScope, id string, cache versionViews) (*currentVersion, error) {
	if v, known := cache[id]; known {
		return v, nil
	}
	cache[id] = nil
	dst, err := loadDestination(ctx, tx, a.Space, id)
	if errors.Is(err, access.ErrConflict) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t := dst.Target
	if t.ProjectID != scope.ProjectID || t.Service != scope.Service || t.Machine.Environment != scope.Environment || s.Use == nil || s.Use(ctx, tx, a, t.Machine) != nil {
		return nil, nil
	}
	active, err := s.activeRelease(ctx, tx, a, t)
	if err != nil {
		return nil, err
	}
	v := &currentVersion{target: t, active: active}
	cache[id] = v
	return v, nil
}

func previousVersion(ctx context.Context, tx *sql.Tx, space string, seq int64, row api.VersionReportRow) (*api.VersionObservation, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT e.snapshot FROM delivery_version_evidence e
 JOIN delivery_version_reports p ON p.space_id=e.space_id AND p.id=e.report_id
 WHERE e.space_id=? AND e.target_id=? AND e.revision=? AND p.removed_at=0 AND e.observed=1
 AND e.rowid<? AND e.checked_at<=? ORDER BY e.checked_at DESC,e.rowid DESC LIMIT 1`, space, row.TargetID, row.Revision, seq, row.File.CheckedAt).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var prior api.VersionReportRow
	if json.Unmarshal(raw, &prior) != nil || prior.VersionSelection != row.VersionSelection || prior.File.Actual == nil {
		return nil, access.ErrConflict
	}
	return &api.VersionObservation{CheckedAt: prior.File.CheckedAt, Actual: *prior.File.Actual}, nil
}

func fileState(v api.ServiceVersionResult) string {
	switch v.State {
	case "match", "unreachable", "stale":
		return v.State
	case "different", "missing":
		return "different"
	case "empty", "untracked":
		return "empty"
	default:
		return "unknown"
	}
}

// Compare content digests within a platform and artifact kind, never
// deployment slot IDs (a new slot is minted independently on every host).
func summarizeVersions(report *api.ServiceVersionReport) {
	var counts api.VersionCounts
	versions := map[string]string{}
	for _, row := range report.Rows {
		switch row.State {
		case "match":
			counts.Match++
		case "different":
			counts.Different++
		case "unreachable":
			counts.Unreachable++
		case "empty":
			counts.Empty++
		case "stale":
			counts.Stale++
		default:
			counts.Unknown++
		}
		if actual := row.File.Actual; actual != nil {
			key := actual.Platform + "/" + actual.Kind
			if prev := versions[key]; prev != "" && prev != actual.Digest {
				report.Mixed = true
			}
			versions[key] = actual.Digest
		}
	}
	report.Counts = counts
}

func (s *Service) projectVersionRows(ctx context.Context, tx *sql.Tx, a access.Subject, report *api.ServiceVersionReport, cache versionViews, detail bool) error {
	// Compute supersession only against reports which have not been removed.
	rows, err := tx.QueryContext(ctx, `SELECT e.rowid,e.target_id,e.revision,e.snapshot,d.snapshot,EXISTS(
  SELECT 1 FROM delivery_version_evidence newer
  JOIN delivery_version_reports p ON newer.space_id=p.space_id AND newer.report_id=p.id
  WHERE newer.space_id=e.space_id AND newer.target_id=e.target_id AND newer.rowid>e.rowid AND p.removed_at=0)
 FROM delivery_version_evidence e JOIN delivery_targets d ON d.space_id=e.space_id AND d.id=e.target_id AND d.revision=e.revision
 WHERE e.space_id=? AND e.report_id=? ORDER BY e.rowid`, a.Space, report.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	report.Rows = []api.VersionReportRow{}
	report.CanRemove = detail && s.Demand(ctx, tx, "delivery.targets", projects.Scope(report.ProjectID)) == nil
	for rows.Next() {
		var seq, revision int64
		var id string
		var raw, original []byte
		var newer bool
		if err = rows.Scan(&seq, &id, &revision, &raw, &original, &newer); err != nil {
			return err
		}
		current, err := s.versionView(ctx, tx, a, report.VersionScope, id, cache)
		if err != nil {
			return err
		}
		var old destination
		if current == nil || json.Unmarshal(original, &old) != nil || old.Target.ProjectID != report.ProjectID || old.Target.Service != report.Service ||
			old.Target.Machine != current.target.Machine || domain.Physical(old.Target) != domain.Physical(current.target) {
			report.CanRemove = false
			continue
		}
		var row api.VersionReportRow
		if json.Unmarshal(raw, &row) != nil || row.TargetID != id || row.Revision != revision || row.ServerID != current.target.Machine.Target {
			return access.ErrConflict
		}
		row.State = fileState(row.File)
		if newer || current.target.Revision != revision || !sameActivation(row.File.Expected, current.active) {
			row.State = "stale"
		}
		if detail && (row.File.State == "unknown" || row.File.State == "unreachable" || row.File.State == "stale") {
			row.Previous, err = previousVersion(ctx, tx, a.Space, seq, row)
			if err != nil {
				return err
			}
		}
		report.Rows = append(report.Rows, row)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	summarizeVersions(report)
	return nil
}

func sameActivation(expected *api.DeployBaseline, active *api.ActivatedRelease) bool {
	if expected == nil {
		return active == nil
	}
	return active != nil && active.ID == expected.Slot
}

func (s *Service) versionReport(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.VersionReportRef) (api.ServiceVersionReport, error) {
	var out api.ServiceVersionReport
	if ref.ID == "" {
		return out, access.ErrInvalid
	}
	if err := s.versionAccess(ctx, tx, a, ref.VersionScope); err != nil {
		return out, err
	}
	out.VersionReportRef = ref
	err := tx.QueryRowContext(ctx, `SELECT started_at,finished_at FROM delivery_version_reports
 WHERE space_id=? AND project_id=? AND service=? AND environment=? AND id=? AND removed_at=0`,
		a.Space, ref.ProjectID, ref.Service, ref.Environment, ref.ID).Scan(&out.StartedAt, &out.FinishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, access.ErrDenied
	}
	if err != nil {
		return out, err
	}
	if err = s.projectVersionRows(ctx, tx, a, &out, versionViews{}, true); err != nil {
		return out, err
	}
	if len(out.Rows) == 0 {
		return out, access.ErrDenied
	}
	return out, nil
}

func (s *Service) ServiceVersionReport(ctx context.Context, in api.VersionReportRef) (api.ServiceVersionReport, error) {
	var out api.ServiceVersionReport
	err := s.LocalRead(ctx, "delivery.version_report", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = s.versionReport(ctx, tx, a, in)
		return err
	})
	if err != nil {
		return api.ServiceVersionReport{}, err
	}
	return out, nil
}

func (s *Service) ServiceVersionReports(ctx context.Context, in api.VersionReportQuery) (api.VersionReportPage, error) {
	out := api.VersionReportPage{Items: []api.VersionReportSummary{}}
	err := s.LocalRead(ctx, "delivery.version_reports", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if in.Offset < 0 {
			return access.ErrInvalid
		}
		if err := s.versionAccess(ctx, tx, a, in.VersionScope); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id,started_at,finished_at FROM delivery_version_reports
 WHERE space_id=? AND project_id=? AND service=? AND environment=? AND removed_at=0 ORDER BY finished_at DESC,rowid DESC`,
			a.Space, in.ProjectID, in.Service, in.Environment)
		if err != nil {
			return err
		}
		defer rows.Close()
		cache := versionViews{}
		for rows.Next() {
			var report api.ServiceVersionReport
			report.VersionScope = in.VersionScope
			if err = rows.Scan(&report.ID, &report.StartedAt, &report.FinishedAt); err != nil {
				return err
			}
			if err = s.projectVersionRows(ctx, tx, a, &report, cache, false); err != nil {
				return err
			}
			if len(report.Rows) == 0 {
				continue
			}
			if in.Offset > 0 {
				in.Offset--
				continue
			}
			if len(out.Items) == 20 {
				out.More = true
				break
			}
			out.Items = append(out.Items, report.VersionReportSummary)
		}
		return rows.Err()
	})
	if err != nil {
		return api.VersionReportPage{}, err
	}
	return out, nil
}

func (s *Service) ServiceVersionReportRemove(ctx context.Context, in api.VersionReportRef) (api.VersionReportRef, error) {
	err := s.Run(ctx, "delivery.version_report_remove", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		report, err := s.versionReport(ctx, tx, a, in)
		if err != nil {
			return err
		}
		if !report.CanRemove {
			return access.ErrDenied
		}
		if _, err = tx.ExecContext(ctx, "UPDATE delivery_version_reports SET removed_at=? WHERE space_id=? AND id=? AND removed_at=0", s.Bus.Now().UnixMilli(), a.Space, in.ID); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "delivery.version_report_remove", in.ID)
	})
	if err != nil {
		return api.VersionReportRef{}, err
	}
	return in, nil
}
