package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (s *Service) HistoryPage(ctx context.Context, in api.GraphHistoryFilter) (api.GraphHistoryPage, error) {
	out := api.GraphHistoryPage{Items: []api.GraphRun{}}
	err := s.LocalRead(ctx, "engine.history.page", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Demand(ctx, tx, "engine.read", contract.Scope(in.ID)); err != nil {
			return err
		}
		if in.Version < 0 || len(in.Before) > 128 || len(in.Parent) > 128 || len(in.Search) > 512 ||
			!slices.Contains([]string{"", "running", "success", "failed", "partial", "timeout", "cancelled", "review"}, in.Status) {
			return access.ErrInvalid
		}
		var stamp, position int64
		if in.Before != "" {
			err := tx.QueryRowContext(ctx, `SELECT started_at,rowid FROM engine_runs WHERE space_id=? AND graph_id=? AND id=?`, a.Space, in.ID, in.Before).Scan(&stamp, &position)
			if errors.Is(err, sql.ErrNoRows) {
				return access.ErrInvalid
			}
			if err != nil {
				return err
			}
		}
		// Move by (time, rowid) rather than OFFSET so concurrently started runs
		// cannot shift, duplicate or hide records while paging backwards.
		rows, err := tx.QueryContext(ctx, `SELECT id,graph_id,version,entry,source,parent,cause,member,input_digest,status,started_at,finished_at
   FROM engine_runs WHERE space_id=? AND graph_id=? AND (?=0 OR version=?) AND (?='' OR status=?) AND (?='' OR parent=?)
   AND (?=0 OR started_at<? OR (started_at=? AND rowid<?))
   AND (?='' OR instr(lower(id||' '||entry||' '||source||' '||parent||' '||cause),lower(?))>0)
   ORDER BY started_at DESC,rowid DESC LIMIT 26`, a.Space, in.ID, in.Version, in.Version, in.Status, in.Status, in.Parent, in.Parent,
			position, stamp, stamp, position, strings.TrimSpace(in.Search), strings.TrimSpace(in.Search))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if len(out.Items) == 25 {
				out.More = true
				break
			}
			var v api.GraphRun
			if err = rows.Scan(&v.ID, &v.GraphID, &v.Version, &v.Entry, &v.Source, &v.Parent, &v.Cause, &v.Actor, &v.InputDigest, &v.Status, &v.StartedAt, &v.FinishedAt); err != nil {
				return err
			}
			out.Items = append(out.Items, v)
		}
		return rows.Err()
	})
	if err != nil {
		return api.GraphHistoryPage{}, err
	}
	return out, nil
}

func servicePins(draft api.GraphDraft) map[string]bool {
	pins := map[string]bool{}
	for _, n := range draft.Nodes {
		if n.Type != "delivery.deploy" {
			continue
		}
		for _, input := range n.Inputs {
			if input.Name != "target" {
				continue
			}
			pin := input.Value
			if pin == nil && input.From != "" {
				for _, entry := range draft.Nodes {
					if entry.Type != "engine.start" || entry.ID != input.From {
						continue
					}
					for _, p := range entry.Parameters {
						if p.Name == input.Port && p.Kind == "text" && p.Setting == nil {
							pin = p.Default
							break
						}
					}
				}
			}
			if pin != nil {
				if id, _, ok := strings.Cut(*pin, "@"); ok {
					pins[id] = true
				}
			}
		}
	}
	return pins
}

// Return links for the authorized draft and currently published version.
// A matching deployment pin is not evidence that a run actually deployed it.
func (s *Service) ServiceLinks(ctx context.Context, in api.GraphServiceQuery) ([]api.GraphServiceLink, error) {
	out := []api.GraphServiceLink{}
	err := s.LocalRead(ctx, "engine.service.links", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		batch := in.TargetID == ""
		if in.ProjectID == "" || batch && len(in.TargetIDs) == 0 || !batch && len(in.TargetIDs) > 0 || len(in.TargetIDs) > 128 {
			return access.ErrInvalid
		}
		if !batch {
			in.TargetIDs = []string{in.TargetID}
		}
		seen := map[string]bool{}
		for _, id := range in.TargetIDs {
			if id == "" || seen[id] || len(id) > 128 || strings.Contains(id, "@") {
				return access.ErrInvalid
			}
			seen[id] = true
		}
		if s.CheckProject == nil {
			return access.ErrDenied
		}
		if err := s.CheckProject(ctx, tx, a, in.ProjectID, false); err != nil {
			return err
		}
		allow, err := s.ScopeFilter(ctx, tx, "engine.read")
		if err != nil {
			return err
		}
		edit, err := s.ScopeFilter(ctx, tx, "engine.edit")
		if err != nil && !errors.Is(err, access.ErrDenied) {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT g.id,g.draft,v.plan,g.name,g.latest,coalesce(v.name,'') FROM engine_graphs g
    LEFT JOIN engine_versions v ON g.space_id=v.space_id AND g.id=v.graph_id AND g.latest=v.version
    WHERE g.space_id=? AND g.project_id=? ORDER BY g.id`, a.Space, in.ProjectID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var draft api.GraphDraft
			var plan api.GraphPlan
			var current, published []byte
			var graph, name, released string
			var version int64
			if err = rows.Scan(&graph, &current, &published, &name, &version, &released); err != nil {
				return err
			}
			if !allow(contract.Scope(graph)) {
				continue
			}
			// The single-target graph directory includes readable draft
			// references. Surface draft suggestions on cards only to editors.
			if !batch || edit != nil && edit(contract.Scope(graph)) {
				if err = json.Unmarshal(current, &draft); err != nil {
					return err
				}
			}
			if len(published) > 0 {
				if err = json.Unmarshal(published, &plan); err != nil {
					return err
				}
			}
			working, active := servicePins(draft), servicePins(plan.Draft)
			for _, id := range in.TargetIDs {
				link := api.GraphServiceLink{GraphID: graph, Draft: working[id], Published: active[id]}
				if !link.Draft && !link.Published {
					continue
				}
				if batch {
					link.TargetID, link.Name = id, name
					if link.Published {
						link.Version, link.Name = version, released
					}
				}
				out = append(out, link)
			}
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
