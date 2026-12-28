package app

import (
	"context"
	"database/sql"
	"regexp"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type variableRunSource interface {
	ArtifactVariableRuns(context.Context, *sql.Tx, access.Subject, string, string) ([]string, error)
}

var commitPrefix = regexp.MustCompile("^[0-9a-fA-F]{1,64}$")

func (s *Service) artifactRows(ctx context.Context, tx *sql.Tx, a access.Subject, in api.ArtifactQuery) (*sql.Rows, func(api.Artifact) bool, error) {
	var f api.ArtifactFilter
	if in.Filter != nil {
		f = *in.Filter
	}
	if !slices.Contains([]string{"", "file", "directory"}, f.Kind) || !slices.Contains([]string{"", "received", "verified", "invalid"}, f.Verification) ||
		f.Commit != "" && !commitPrefix.MatchString(f.Commit) || len(f.Product) > 80 || len(f.Repository) > 1024 || len(f.Ref) > 512 ||
		len(f.NodeID) > 128 || len(f.Environment) > 128 || len(f.RunID) > 128 || len(f.SetID) > 128 {
		return nil, nil, access.ErrInvalid
	}
	var ids map[string]bool
	if f.SetID != "" {
		if _, err := s.authorize(ctx, tx, a, in.ProjectID, "projects.settings"); err != nil {
			return nil, nil, err
		}
		engine, ok := s.Graph.(variableRunSource)
		if !ok {
			return nil, nil, access.ErrDenied
		}
		runs, err := engine.ArtifactVariableRuns(ctx, tx, a, in.ProjectID, f.SetID)
		if err != nil {
			return nil, nil, err
		}

		ids = make(map[string]bool, len(runs))
		for _, id := range runs {
			ids[id] = true
		}
	}
	// Correlate alias, ref and commit on a single pin, then paginate the
	// matching versions. Ordinary catalog lookups can use the SQL limit.
	bySource := f.Repository != "" || f.Ref != "" || f.Commit != ""
	offset, limit := in.Offset, 51
	var match func(api.Artifact) bool
	if bySource || ids != nil {
		offset, limit = 0, -1
		commit := strings.ToLower(f.Commit)
		match = func(v api.Artifact) bool {
			if ids != nil && !ids[v.RunID] {
				return false
			}
			if !bySource {
				return true
			}
			for _, pin := range v.Pins {
				if (f.Repository == "" || pin.Alias == f.Repository) && (f.Ref == "" || pin.Ref == f.Ref) && strings.HasPrefix(strings.ToLower(pin.Commit), commit) {
					return true
				}
			}
			return false
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT a.id,a.metadata,
 EXISTS (SELECT 1 FROM delivery_holds h WHERE h.space_id=a.space_id AND h.artifact_id=a.id AND h.consumer='manual'),
 COALESCE((SELECT CASE WHEN NOT valid THEN 'invalid' WHEN action='receive' THEN 'received' ELSE 'verified' END
 FROM delivery_checks c WHERE c.space_id=a.space_id AND c.artifact_id=a.id ORDER BY at DESC,rowid DESC LIMIT 1),'received') AS state
 FROM delivery_artifacts a WHERE a.space_id=?1 AND a.project_id=?2 AND (?3='' OR a.id=?3)
 AND (?4='' OR instr(lower(json_extract(CAST(a.metadata AS TEXT),'$.product.name')),lower(?4))>0)
 AND (?5='' OR json_extract(CAST(a.metadata AS TEXT),'$.product.kind')=?5)
 AND (?6='' OR state=?6)
 AND (?7='' OR json_extract(CAST(a.metadata AS TEXT),'$.nodeId')=?7)
 AND (?8='' OR json_extract(CAST(a.metadata AS TEXT),'$.environment')=?8)
 AND (?9='' OR json_extract(CAST(a.metadata AS TEXT),'$.runId')=?9)
 ORDER BY a.created_at DESC,a.id LIMIT ?10 OFFSET ?11`,
		a.Space, in.ProjectID, in.ID, f.Product, f.Kind, f.Verification, f.NodeID, f.Environment, f.RunID, limit, offset)
	return rows, match, err
}
