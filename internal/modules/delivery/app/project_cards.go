package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// ProjectCards runs inside the collection's read transaction. Do not invoke
// Overview per row, or expose a count before intersecting the live scopes.
func (s *Service) ProjectCards(ctx context.Context, tx *sql.Tx, a access.Subject, ids []string) (map[string]*api.ProjectDeliveryCard, error) {
	if len(ids) == 0 || s.Bus.Require(ctx, tx, "delivery") != nil {
		return nil, nil
	}
	allow := map[string]access.Filter{}
	for _, point := range []string{"projects.read", "delivery.read", "delivery.build", "delivery.artifacts", "delivery.execute", "delivery.approve", "delivery.request"} {
		filter, err := s.ScopeFilter(ctx, tx, point)
		if errors.Is(err, access.ErrDenied) {
			filter = func(api.Scope) bool { return false }
		} else if err != nil {
			return nil, err
		}
		allow[point] = filter
	}
	cards := map[string]*api.ProjectDeliveryCard{}
	var repositories, builds, deployments, releases []string
	for _, id := range ids {
		scope := projects.Scope(id)
		if !allow["projects.read"](scope) || !allow["delivery.read"](scope) {
			continue
		}
		cards[id] = &api.ProjectDeliveryCard{}
		repositories = append(repositories, id)
		if s.Use != nil && allow["delivery.build"](scope) {
			builds = append(builds, id)
		}
		if !allow["delivery.artifacts"](scope) {
			continue
		}
		if s.Use != nil {
			deployments = append(deployments, id)
		}
		if allow["delivery.approve"](scope) || allow["delivery.execute"](scope) || allow["delivery.request"](scope) {
			releases = append(releases, id)
		}
	}
	// ACL checks on a machine are shared across activity rows, but never
	// across transactions, spaces or members.
	checked := map[api.ProjectUse]bool{}
	canUse := func(m api.ProjectUse) bool {
		if _, ok := checked[m]; !ok {
			checked[m] = s.Use(ctx, tx, a, m) == nil
		}
		return checked[m]
	}
	for _, category := range []struct {
		ids  []string
		kind string
	}{
		{repositories, "repository"},
		{releases, "release"},
		{deployments, "deployment"},
		{builds, "build"},
	} {
		for batch := range slices.Chunk(category.ids, 16) {
			args := make([]any, 17)
			args[0] = a.Space
			for i, id := range batch {
				args[i+1] = id
			}
			var err error
			var rows *sql.Rows
			switch category.kind {
			case "repository":
				rows, err = tx.QueryContext(ctx, cardRepositories, args...)
			case "release":
				rows, err = tx.QueryContext(ctx, cardReleases, args...)
			case "deployment":
				rows, err = tx.QueryContext(ctx, cardDeployments, args...)
			case "build":
				rows, err = tx.QueryContext(ctx, cardBuilds, args...)
			default:
				return nil, access.ErrInvalid
			}
			if err != nil {
				return nil, err
			}
			err = s.readProjectCards(rows, a.Space, category.kind, cards, canUse, len(batch))
			rows.Close()
			if err != nil {
				return nil, err
			}
		}
	}
	return cards, nil
}

const cardRepositories = `SELECT project_id,project_id,0,'',definition,'' FROM delivery_sources
 WHERE space_id=? AND project_id IN (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`
const cardReleases = `SELECT project_id,id,created_at,state,snapshot,'' FROM delivery_releases
 WHERE space_id=? AND project_id IN (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) AND state!='preview'
 ORDER BY created_at DESC,rowid DESC`
const cardDeployments = `SELECT project_id,id,created_at,status,snapshot,'' FROM delivery_deployments
 WHERE space_id=? AND project_id IN (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
 ORDER BY created_at DESC,id`

// Resolve the latest profile, as in buildName, rather than trusting the
// historic machine saved in a build. Never select build output or logs.
const cardBuilds = `SELECT b.project_id,b.id,b.started_at,b.status,p.snapshot,
 json_extract(CAST(b.result AS TEXT),'$.nodeId')
 FROM delivery_builds b JOIN delivery_profiles p ON p.space_id=b.space_id AND
 p.id=json_extract(CAST(b.result AS TEXT),'$.profileId') AND p.project_id=b.project_id AND
 p.revision=(SELECT max(revision) FROM delivery_profiles WHERE space_id=p.space_id AND id=p.id)
 WHERE b.space_id=? AND b.project_id IN (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
 AND json_extract(CAST(b.result AS TEXT),'$.id')=b.id
 AND json_extract(CAST(b.result AS TEXT),'$.projectId')=b.project_id
 AND json_extract(CAST(p.snapshot AS TEXT),'$.Definition.id')=p.id
 ORDER BY b.started_at DESC,b.id`

func (s *Service) readProjectCards(rows *sql.Rows, space, kind string, cards map[string]*api.ProjectDeliveryCard, canUse func(api.ProjectUse) bool, count int) error {
	seen := map[string]bool{}
	for len(seen) < count && rows.Next() {
		var project, id, state, node string
		var at int64
		var data []byte
		if err := rows.Scan(&project, &id, &at, &state, &data, &node); err != nil {
			return err
		}
		card := cards[project]
		if card == nil || seen[project] {
			continue
		}
		if kind != "repository" && at <= card.LatestAt && card.LatestKind != "" {
			seen[project] = true
			continue
		}
		switch kind {
		case "repository":
			seen[project] = true
			var repo api.RepoSet
			if json.Unmarshal(data, &repo) == nil && repo.ProjectID == project {
				card.Repositories = len(repo.Items)
			}
			continue
		case "release":
			var r release
			if json.Unmarshal(data, &r) != nil || r.ID != id || r.ProjectID != project || r.Requester.Space != space || r.State == "preview" || r.CreatedAt != at {
				continue
			}
			state = s.releaseStatus(r).State
		case "deployment":
			var d deployment
			if json.Unmarshal(data, &d) != nil || d.ID != id || d.Input.ProjectID != project || d.CreatedAt != at ||
				d.Target.Machine.ProjectID != project || !canUse(d.Target.Machine) {
				continue
			}
			state = d.Status
		case "build":
			var v profile
			if json.Unmarshal(data, &v) != nil || v.Definition.ProjectID != project || v.Definition.Machine.ProjectID != project || v.Definition.Machine.Target != node ||
				!domain.ValidProfile(v.Definition) || !canUse(v.Definition.Machine) {
				continue
			}
		}
		card.LatestKind, card.LatestStatus, card.LatestAt = kind, state, at
		seen[project] = true
	}
	return rows.Err()
}
