package app

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

func (s *Service) CredentialConsumers(ctx context.Context, tx *sql.Tx, a access.Subject, v api.Credential, history bool, out *api.VaultUsage) error {
	// The verifier requests only locations that can actually be tested.
	if history {
		if v.Purpose == "integration" {
			return s.credentialHooks(ctx, tx, a, v, out)
		}
		if v.Purpose == "delivery" || v.Purpose == "connection" {
			if err := s.credentialProtection(ctx, tx, a, v, out); err != nil {
				return err
			}
		}
		if v.Purpose == "connection" {
			return s.credentialMachines(ctx, tx, a, v, out)
		}
	}
	if v.Purpose != "delivery" {
		return nil
	}
	out.Sources = append(out.Sources, "delivery")
	// Opaque IDs are stored verbatim in the JSON. This is only a prefilter;
	// re-read each authorized set and match each credential field exactly.
	rows, err := tx.QueryContext(ctx, `SELECT project_id FROM delivery_sources WHERE space_id=?
        AND instr(CAST(definition AS TEXT),?)>0 ORDER BY project_id`, a.Space, v.ID)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		p, e := s.authorize(ctx, tx, a, id, "")
		if e != nil {
			continue
		}
		set, _, e := sources(ctx, tx, a.Space, id)
		if e != nil {
			return e
		}
		if set.ProjectID != id {
			continue
		}
		allowed := false
		if v.State == "active" && s.Check(ctx, tx, "vault.use") == nil {
			if _, e = s.authorize(ctx, tx, a, id, "delivery.sources"); e == nil {
				_, e = s.admit(ctx, tx, a, api.RepoRef{ProjectID: id, Revision: set.Revision})
				allowed = e == nil
			}
		}
		for _, item := range set.Items {
			if item.CredentialID != v.ID {
				continue
			}
			loc := api.VaultLocation{Kind: "repository", ID: id, Revision: set.Revision, Alias: item.Alias}
			out.Current = append(out.Current, api.VaultConsumer{VaultLocation: loc, Name: sanitize.Redact(p.Name), Version: item.Version, State: "configured", CanVerify: allowed && item.Version == v.Version})
		}
	}
	if !history {
		return ctx.Err()
	}
	return s.credentialLocks(ctx, tx, a, v, out)
}

func (s *Service) credentialLocks(ctx context.Context, tx *sql.Tx, a access.Subject, v api.Credential, out *api.VaultUsage) error {
	rows, err := tx.QueryContext(ctx, `SELECT project_id,id,created_at,context FROM delivery_locks WHERE space_id=?
        AND json_extract(CAST(context AS TEXT),'$.Actor.Member')=?
        ORDER BY created_at DESC,id LIMIT 100`, a.Space, a.Member)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var project, lock string
		var at int64
		var raw []byte
		if err = rows.Scan(&project, &lock, &at, &raw); err != nil {
			return err
		}
		var f sourceContext
		if err = json.Unmarshal(raw, &f); err != nil {
			return err
		}
		if f.Actor != a || f.Set.ProjectID != project {
			continue
		}
		p, e := s.authorize(ctx, tx, a, project, "")
		if e != nil {
			continue
		}
		for _, item := range f.Set.Items {
			if item.CredentialID != v.ID {
				continue
			}
			loc := api.VaultLocation{Kind: "lock", ID: project, Revision: f.Set.Revision, Alias: item.Alias}
			out.History = append(out.History, api.VaultConsumer{VaultLocation: loc, RecordID: lock, Name: sanitize.Redact(p.Name), Version: item.Version, State: "locked", At: at})
		}
	}
	return rows.Err()
}

// Browse the saved alias through the existing address, host-key and project
// guards. Never expose repository contents, refs or network diagnostics.
func (s *Service) VerifyCredentialConsumer(ctx context.Context, loc api.VaultLocation) (string, error) {
	result, err := s.BrowseRepository(ctx, api.RepoBrowse{ProjectID: loc.ID, Revision: loc.Revision, Alias: loc.Alias, Action: "refs"})
	if err != nil {
		return "", err
	}
	if result.Failure != "" {
		return "failed", nil
	}
	return "connected", nil
}
