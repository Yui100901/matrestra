package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/search"
)

// Resolve parent labels once, then intersect the ordinary project grants as
// in authorize. Scope filters and machine decisions live for this read only.
func (s *Service) searchProjects(ctx context.Context, tx *sql.Tx, into *search.Collector, point string) (map[string]string, error) {
	read, err := s.ScopeFilter(ctx, tx, "delivery.read")
	if err != nil {
		return nil, err
	}
	var extra access.Filter
	if point != "" {
		extra, err = s.ScopeFilter(ctx, tx, point)
		if err != nil {
			return nil, err
		}
	}
	names, err := into.Parents("projects")
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for id, name := range names {
		scope := projects.Scope(id)
		if read(scope) && (extra == nil || extra(scope)) {
			out[id] = name
		}
	}
	return out, nil
}

func (s *Service) FindRepositories(ctx context.Context, tx *sql.Tx, a access.Subject, into *search.Collector) error {
	names, err := s.searchProjects(ctx, tx, into, "")
	if err != nil || len(names) == 0 {
		return err
	}
	rows, err := tx.QueryContext(ctx, "SELECT project_id,definition FROM delivery_sources WHERE space_id=?", a.Space)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var project string
		var raw []byte
		if err := rows.Scan(&project, &raw); err != nil {
			return err
		}
		name, ok := names[project]
		if !ok {
			continue
		}
		// The only per-project key is the alias. No URL, ref, path or credential.
		var set struct {
			ProjectID string `json:"projectId"`
			Items     []struct {
				Alias string `json:"alias"`
			} `json:"items"`
		}
		if json.Unmarshal(raw, &set) != nil || set.ProjectID != project {
			return access.ErrConflict
		}
		for _, spec := range set.Items {
			into.Add(api.ResourceHit{Kind: "repository", ID: spec.Alias, Name: spec.Alias, ParentID: project, Parent: name}, "代码仓库 git")
		}
	}
	return rows.Err()
}

func (s *Service) FindArtifacts(ctx context.Context, tx *sql.Tx, a access.Subject, into *search.Collector) error {
	names, err := s.searchProjects(ctx, tx, into, "delivery.artifacts")
	if err != nil || len(names) == 0 {
		return err
	}
	rows, err := tx.QueryContext(ctx, "SELECT project_id,id,metadata FROM delivery_artifacts WHERE space_id=?", a.Space)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var project, id string
		var raw []byte
		if err := rows.Scan(&project, &id, &raw); err != nil {
			return err
		}
		name, ok := names[project]
		if !ok {
			continue
		}
		var v api.Artifact
		if json.Unmarshal(raw, &v) != nil || v.ID != id || v.ProjectID != project {
			return access.ErrConflict
		}
		into.Add(api.ResourceHit{Kind: "artifact", ID: id, Name: v.Product.Name, ParentID: project, Parent: name}, "构建产物", v.BuildID, "v"+strconv.FormatInt(v.Version, 10))
	}
	return rows.Err()
}

func (s *Service) FindBuilds(ctx context.Context, tx *sql.Tx, a access.Subject, into *search.Collector) error {
	if s.Use == nil {
		return nil
	}
	names, err := s.searchProjects(ctx, tx, into, "delivery.build")
	if err != nil || len(names) == 0 {
		return err
	}
	// As in BuildDetail, check the current profile and machine. Logs stay with builds.
	rows, err := tx.QueryContext(ctx, `SELECT b.project_id,b.id,b.status,p.snapshot,
 json_extract(CAST(b.result AS TEXT),'$.nodeId')
 FROM delivery_builds b JOIN delivery_profiles p ON p.space_id=b.space_id AND
 p.id=json_extract(CAST(b.result AS TEXT),'$.profileId') AND p.project_id=b.project_id AND
 p.revision=(SELECT max(revision) FROM delivery_profiles WHERE space_id=p.space_id AND id=p.id)
 WHERE b.space_id=? AND json_extract(CAST(b.result AS TEXT),'$.id')=b.id
 AND json_extract(CAST(b.result AS TEXT),'$.projectId')=b.project_id
 AND json_extract(CAST(p.snapshot AS TEXT),'$.Definition.id')=p.id`, a.Space)
	if err != nil {
		return err
	}
	defer rows.Close()
	checked := map[api.ProjectUse]bool{}
	for rows.Next() {
		var project, id, state, node string
		var raw []byte
		if err := rows.Scan(&project, &id, &state, &raw, &node); err != nil {
			return err
		}
		name, ok := names[project]
		if !ok {
			continue
		}
		var v profile
		if json.Unmarshal(raw, &v) != nil || v.Definition.ProjectID != project || v.Definition.Machine.ProjectID != project ||
			v.Definition.Machine.Target != node || !domain.ValidProfile(v.Definition) {
			continue
		}
		machine := v.Definition.Machine
		if _, ok := checked[machine]; !ok {
			checked[machine] = s.Use(ctx, tx, a, machine) == nil
		}
		if checked[machine] {
			into.Add(api.ResourceHit{Kind: "build", ID: id, Name: v.Definition.Name, ParentID: project, Parent: name, Status: state}, "构建")
		}
	}
	return rows.Err()
}
