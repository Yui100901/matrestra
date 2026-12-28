package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type serverLocation struct{ server, environment string }

// ServerReleases is called by the projects owner after checking each
// server, project, environment and catalog grant. A project link on its
// own never grants access to deployments or a graph run.
func (s *Service) ServerReleases(ctx context.Context, tx *sql.Tx, a access.Subject, items []api.ServerProject) error {
	if s.Use == nil || s.Project == nil || s.Bus.Require(ctx, tx, "delivery") != nil {
		return nil
	}
	groups := map[string]map[serverLocation]*api.ServerProject{}
	for i := range items {
		row := &items[i]
		if groups[row.ProjectID] == nil {
			groups[row.ProjectID] = map[serverLocation]*api.ServerProject{}
		}
		groups[row.ProjectID][serverLocation{row.ServerID, row.EnvironmentID}] = row
	}
	for id, locations := range groups {
		p, err := s.authorize(ctx, tx, a, id, "delivery.artifacts")
		if errors.Is(err, access.ErrDenied) {
			continue
		}
		if err != nil {
			return err
		}
		if p.ID != id || p.Retired {
			continue
		}
		if err = s.serverReleases(ctx, tx, a, id, locations); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) serverReleases(ctx context.Context, tx *sql.Tx, a access.Subject, project string, locations map[serverLocation]*api.ServerProject) error {
	rows, err := tx.QueryContext(ctx, `SELECT p.id,p.revision,p.snapshot,coalesce(s.name,'')
 FROM delivery_targets p LEFT JOIN delivery_services s ON s.space_id=p.space_id AND s.project_id=p.project_id
 AND s.service=json_extract(CAST(p.snapshot AS TEXT),'$.Target.service')
 WHERE p.space_id=? AND p.project_id=? AND p.removed=0 AND coalesce(s.removed,0)=0
 AND p.revision=(SELECT MAX(revision) FROM delivery_targets WHERE space_id=p.space_id AND id=p.id)
 ORDER BY s.name,p.id`, a.Space, project)
	if err != nil {
		return err
	}
	defer rows.Close()
	var targets []api.DeployTarget
	names := map[string]string{}
	for rows.Next() {
		var id, name string
		var revision int64
		var raw []byte
		if err := rows.Scan(&id, &revision, &raw, &name); err != nil {
			return err
		}
		var dst destination
		if json.Unmarshal(raw, &dst) != nil {
			return access.ErrConflict
		}
		t := dst.Target
		m := t.Machine
		if locations[serverLocation{m.Target, m.Environment}] == nil ||
			t.ProjectID != project || t.ID != id || t.Revision != revision || t.Remove || !domain.ValidTarget(t.DeployConfig) ||
			m.Target != dst.Binding.NodeID || t.Fingerprint != dst.Binding.Trusted.Fingerprint || t.CredentialVersion != dst.Binding.Version {
			continue
		}
		if s.CheckEnvironment != nil && s.CheckEnvironment(ctx, tx, a.Space, project, m.Environment) != nil {
			continue
		}
		if s.Use(ctx, tx, a, m) != nil {
			continue
		}
		if name == "" {
			name = t.Name
		}
		names[id] = name
		targets = append(targets, t)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	failures := map[string]*api.DeliveryActivity{}
	releases, err := s.releaseActivity(ctx, tx, a, api.DeployTargetsQuery{ID: project}, targets, failures)
	if err != nil {
		return err
	}
	for i, t := range targets {
		m := t.Machine
		owner := locations[serverLocation{m.Target, m.Environment}]
		item := api.ServerServiceRelease{ServiceRelease: releases[i], Service: t.Service, Name: names[t.ID], TargetName: t.Name, LastFailure: failures[t.ID]}
		for _, v := range s.versionPlan(ctx, tx, a, t).expected {
			item.Images = append(item.Images, api.ServerReleaseImage{Stack: v.Stack, Service: v.Service, Name: v.Name, Digest: v.Expected})
		}
		owner.Services = append(owner.Services, item)
	}
	return nil
}
