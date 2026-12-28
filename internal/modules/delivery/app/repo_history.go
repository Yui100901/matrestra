package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// RepositoryHistory pages all project locks. A run picker can only offer the
// current member's locks for the current sources, credentials and choices.
func (s *Service) RepositoryHistory(ctx context.Context, in api.RepoHistoryQuery) (api.RepoHistoryPage, error) {
	out := api.RepoHistoryPage{Items: []api.RepoLock{}}
	if in.Offset < 0 || in.Offset%50 != 0 || in.ID != "" && (in.Offset != 0 || len(in.ID) != 26) {
		return api.RepoHistoryPage{}, access.ErrInvalid
	}
	err := s.LocalRead(ctx, "delivery.repositories", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		_, err := s.authorize(ctx, tx, a, in.ProjectID, "")
		if err != nil {
			return err
		}
		var revision int64
		stamp, uses := "", "[]"
		var allowSelection bool
		if in.ForRun {
			if err := s.Demand(ctx, tx, "delivery.checkout", contract.Scope(in.ProjectID)); err != nil {
				return err
			}
			set, _, err := sources(ctx, tx, a.Space, in.ProjectID)
			if err != nil {
				return err
			}
			if len(set.Items) == 0 {
				return nil
			}
			live, err := s.admit(ctx, tx, a, api.RepoRef{ProjectID: in.ProjectID, Revision: set.Revision})
			if err != nil {
				return err
			}
			encoded, err := json.Marshal(live.Uses)
			if err != nil {
				return err
			}
			revision, stamp, uses = set.Revision, live.Sources, string(encoded)
			allowSelection = s.Demand(ctx, tx, "delivery.sources", contract.Scope(in.ProjectID)) == nil
		}
		rows, err := tx.QueryContext(ctx, `SELECT metadata FROM delivery_locks WHERE space_id=? AND project_id=? AND (?='' OR id=?) AND
   (?=0 OR (json_extract(CAST(context AS TEXT),'$.Actor.Member')=? AND json_extract(CAST(context AS TEXT),'$.Actor.MemberRevision')=?
   AND json_extract(CAST(metadata AS TEXT),'$.revision')=? AND json_extract(CAST(context AS TEXT),'$.Sources')=?
   AND json_extract(CAST(context AS TEXT),'$.Uses')=json(?)
   AND (?=1 OR json_array_length(CAST(context AS TEXT),'$.Choices') IS NULL)))
   ORDER BY created_at DESC,id LIMIT 51 OFFSET ?`, a.Space, in.ProjectID, in.ID, in.ID, in.ForRun, a.Member, a.MemberRevision, revision, stamp, uses, allowSelection, in.Offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if len(out.Items) == 50 {
				out.More = true
				break
			}
			var raw []byte
			var v api.RepoLock
			if err = rows.Scan(&raw); err != nil {
				return err
			}
			if err = json.Unmarshal(raw, &v); err != nil {
				return err
			}
			out.Items = append(out.Items, v)
		}
		return rows.Err()
	})
	if err != nil {
		return api.RepoHistoryPage{}, err
	}
	return out, nil
}

func (s *Service) choices(ctx context.Context, tx *sql.Tx, f sourceContext, overrides []api.RepoChoice) (sourceContext, error) {
	if len(overrides) == 0 {
		return f, nil
	}
	if _, err := s.authorize(ctx, tx, f.Actor, f.Set.ProjectID, "delivery.sources"); err != nil {
		return sourceContext{}, err
	}
	if len(overrides) > len(f.Set.Items) {
		return sourceContext{}, access.ErrInvalid
	}
	seen := make(map[string]bool)
	for _, v := range overrides {
		if seen[v.Alias] || !slices.ContainsFunc(f.Set.Items, func(r api.RepoSpec) bool { return r.Alias == v.Alias }) ||
			!domain.ValidRef(v.Kind, v.Ref) || !domain.SHA(v.Commit) || v.Kind == "sha" && v.Commit != v.Ref {
			return sourceContext{}, access.ErrInvalid
		}
		seen[v.Alias] = true
	}
	f.Choices = slices.Clone(overrides)
	return f, nil
}
