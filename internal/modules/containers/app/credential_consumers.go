package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

// CredentialConsumers includes only managed registry settings where
// RegistryConfig would reveal the credential field. Inherited defaults
// count once. Do not contact a registry or open a connection to Docker.
func (s *Service) CredentialConsumers(ctx context.Context, tx *sql.Tx, a access.Subject, v api.Credential, full bool, out *api.VaultUsage) error {
	if !full || v.Purpose != "delivery" {
		return nil
	}
	out.Sources = append(out.Sources, "containers")
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT project_id,engine<>'' FROM containers_registries
        WHERE space_id=? AND json_extract(CAST(config AS TEXT),'$.credential')=? ORDER BY 1,2`, a.Space, v.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var perHost bool
		if err = rows.Scan(&id, &perHost); err != nil {
			return err
		}
		project, e := s.read(ctx, tx, a, id)
		if e != nil || project.ID != id {
			continue
		}
		hosts := api.ContainerPage{}
		if perHost {
			if s.Delivery == nil {
				continue
			}
			targets, e := s.Delivery.VisibleTargets(ctx, tx, a, id)
			if e != nil {
				continue
			}
			for _, target := range targets {
				if target.Stage != "test" {
					continue
				}
				host, _, e := s.host(ctx, tx, a.Space, target)
				if e == nil && host.ProjectID == id {
					hosts.Targets = append(hosts.Targets, host)
				}
			}
			if err = s.projectServers(ctx, tx, a, id, &hosts); err != nil {
				return err
			}
		} else {
			hosts.Targets = []api.ContainerHost{{ContainerTarget: api.ContainerTarget{ProjectID: id}}}
		}
		seen := map[string]bool{}
		for _, h := range hosts.Targets {
			if h.DisabledImages || seen[h.Engine] {
				continue
			}
			_, p, e := s.registryOwner(ctx, tx, a, h.ContainerTarget)
			r := p.Registry
			if e != nil || r == nil || !r.managed || r.inherited || r.Credential != v.ID || r.Version < 1 {
				continue
			}
			seen[h.Engine] = true
			loc := api.VaultLocation{Kind: "registry", ID: id, Revision: p.Revision}
			name := sanitize.Redact(project.Name)
			if perHost {
				loc.Kind, loc.Alias = "host_registry", h.TargetID
				name += " · " + sanitize.Redact(h.Name)
			}
			out.Current = append(out.Current, api.VaultConsumer{VaultLocation: loc, Name: name, Version: r.Version, State: "configured"})
		}
	}
	return rows.Err()
}
