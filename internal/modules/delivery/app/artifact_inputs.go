package app

import (
	"context"
	"database/sql"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// ArtifactSource supplies local pins for the engine's manual-entry probe.
// The engine checks each actual consumer with its normal Authorize method,
// including machine grant, deployment policy, stage and revision.
func (s *Service) ArtifactSource(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.ArtifactRef) (contract.ArtifactSource, error) {
	var out contract.ArtifactSource
	if err := s.CheckGraphArtifact(ctx, tx, a, ref, "", nil); err != nil {
		return out, err
	}
	original, err := s.readOriginal(ctx, tx, a.Space, ref)
	if err != nil {
		return out, err
	}
	out.Item = original.Meta
	if out.Item.Product.Kind != "file" && out.Item.Product.Kind != "directory" || len(out.Item.Digest) != 64 {
		return out, access.ErrConflict
	}

	registered, err := projectServices(ctx, tx, a.Space, ref.ProjectID)
	if err != nil {
		return out, err
	}
	products := map[string][]string{}
	for _, v := range registered {
		products[v.Service] = v.Products
	}
	// Explicit service product associations narrow suggestions. Legacy
	// targets without a catalog association rely on the graph's port.
	rows, err := tx.QueryContext(ctx, `SELECT id||'@'||revision, json_extract(CAST(snapshot AS TEXT),'$.Target.service')
 FROM delivery_targets d WHERE space_id=? AND project_id=? AND removed=0 AND revision=(
 SELECT MAX(revision) FROM delivery_targets WHERE space_id=d.space_id AND id=d.id) ORDER BY id`, a.Space, ref.ProjectID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var pin, service string
		if err = rows.Scan(&pin, &service); err != nil {
			return out, err
		}
		list := products[service]
		if len(list) == 0 || slices.Contains(list, out.Item.Product.Name) {
			out.Targets = append(out.Targets, pin)
		}
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	if out.Item.Product.Kind == "directory" {
		profiles, err := tx.QueryContext(ctx, `SELECT id||'@'||MAX(revision) FROM delivery_profiles WHERE space_id=? AND project_id=? GROUP BY id ORDER BY id`, a.Space, ref.ProjectID)
		if err != nil {
			return out, err
		}
		defer profiles.Close()
		for profiles.Next() {
			var pin string
			if err = profiles.Scan(&pin); err != nil {
				return out, err
			}
			out.Profiles = append(out.Profiles, pin)
		}
		if err = profiles.Err(); err != nil {
			return out, err
		}
	}
	return out, nil
}
