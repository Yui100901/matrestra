package app

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (v versionEvidence) observed() bool {
	if v.File.Actual != nil {
		return true
	}
	for _, img := range v.Images {
		if img.Actual != "" {
			return true
		}
	}
	return false
}

func inconclusive(state string) bool {
	return state == "unknown" || state == "unreachable" || state == "stale"
}

// Look back through non-removed reports at read time. Keeping a copy of a
// previous digest in the new snapshot would bypass later soft deletion.
func previousVersions(ctx context.Context, tx *sql.Tx, space string, seq int64, engine string, row *api.VersionReportRow) error {
	file := inconclusive(row.File.State)
	type component struct{ platform, stack, service, name string }
	key := func(img api.VersionImage) component { return component{img.Platform, img.Stack, img.Service, img.Name} }
	missing := map[component]*api.VersionImage{}
	for i := range row.Images {
		img := &row.Images[i]
		if inconclusive(img.State) {
			missing[key(*img)] = img
		}
	}
	if !file && len(missing) == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT e.snapshot FROM delivery_version_evidence e
 JOIN delivery_version_reports p ON p.space_id=e.space_id AND p.id=e.report_id
 WHERE e.space_id=? AND e.target_id=? AND e.revision=? AND p.removed_at=0 AND e.observed=1
 AND e.rowid<? AND e.checked_at<=? ORDER BY e.checked_at DESC,e.rowid DESC`, space, row.TargetID, row.Revision, seq, row.File.CheckedAt)
	if err != nil {
		return err
	}
	defer rows.Close()
	for (file || len(missing) > 0) && rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		var prior versionEvidence
		if json.Unmarshal(raw, &prior) != nil || prior.VersionSelection != row.VersionSelection {
			return access.ErrConflict
		}
		if file && prior.File.Actual != nil {
			row.Previous = &api.VersionObservation{CheckedAt: prior.File.CheckedAt, Actual: *prior.File.Actual}
			file = false
		}
		if engine == "" || engine != prior.Engine {
			continue
		}
		for _, img := range prior.Images {
			if current := missing[key(img)]; current != nil && img.CheckedAt <= current.CheckedAt && img.Actual != "" {
				current.Previous = &api.VersionImageObservation{CheckedAt: img.CheckedAt, Actual: img.Actual}
				delete(missing, key(img))
			}
		}
	}
	return rows.Err()
}
