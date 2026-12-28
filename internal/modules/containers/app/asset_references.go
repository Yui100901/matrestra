package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// A project and the independent server view can address the same engine.
// Return categories only. Names of other projects, backups, operators and
// operations must not become visible via a resource on the same engine.
type assetReferences map[string][]string

func (r assetReferences) add(key, category string) {
	if !slices.Contains(r[key], category) {
		r[key] = append(r[key], category)
	}
}

func (r assetReferences) record(o operation, category string) error {
	if !domain.Digest(o.Image) {
		return access.ErrConflict
	}
	r.add("image:"+o.Image, category)
	// Classic engines identify the same backup by config while containerd
	// may expose its manifest. Preserve both immutable aliases.
	if o.Manifest != "" {
		if !domain.Digest(o.Manifest) {
			return access.ErrConflict
		}
		r.add("image:"+o.Manifest, category)
	}
	if o.Kind == "capture" && domain.Digest(o.Source.Image) {
		r.add("image:"+o.Source.Image, category)
	}
	if recreation(o.Kind) {
		if o.Swap == nil || !domain.Digest(o.Swap.Image) || !domain.Digest(o.Swap.OriginalImage) {
			return access.ErrConflict
		}
		r.add("image:"+o.Swap.OriginalImage, category)
		r.add("image:"+o.Swap.Image, category)
	}
	for _, m := range o.Mounts {
		if m.Type != "volume" || m.Name == "" {
			return access.ErrConflict
		}
		// A restore maps its source volume into a new volume on this engine.
		// Its SourceName belongs only to the backup's original engine.
		r.add("volume:"+m.Name, category)
	}
	return nil
}

// Never infer freedom from a partial operations page. Pending transfers
// and recoveries retain references until resolved. A completed backup
// retains its source image and volumes while its verified package exists.
func engineReferences(ctx context.Context, tx *sql.Tx, space, engine string) (assetReferences, error) {
	rows, err := tx.QueryContext(ctx, `SELECT o.id,o.project_id,o.state,o.snapshot,p.digest
 FROM containers_operations o
 LEFT JOIN containers_packages p ON p.space_id=o.space_id AND p.id=o.id AND p.project_id=o.project_id AND p.kind='capture'
 WHERE o.space_id=? AND json_extract(CAST(o.snapshot AS TEXT),'$.host.engine')=?
 AND o.state IN ('success','queued','running','inspecting','review')
 AND json_extract(CAST(o.snapshot AS TEXT),'$.kind') IN ('capture','restore','recreate','recover')
 AND (o.state<>'success' OR p.id IS NOT NULL)`, space, engine)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	refs := assetReferences{}
	for rows.Next() {
		var o operation
		var raw []byte
		var id, project, state string
		var digest sql.NullString
		if err := rows.Scan(&id, &project, &state, &raw, &digest); err != nil {
			return nil, err
		}
		if json.Unmarshal(raw, &o) != nil || o.ID != id || o.ProjectID != project || o.State != state || o.Binding.Actor.Space != space ||
			o.Host.Engine != engine || o.Host != o.Binding.Host {
			return nil, access.ErrConflict
		}
		category := "transfer"
		if state == "success" {
			if o.Kind != "capture" || o.PackageID != o.ID || !digest.Valid || digest.String != o.Digest || !domain.Digest(o.Digest) {
				return nil, access.ErrConflict
			}
			category = "backup"
		} else if recreation(o.Kind) {
			category = "recovery"
		}
		if err := refs.record(o, category); err != nil {
			return nil, err
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, list := range refs {
		slices.Sort(list)
	}
	return refs, nil
}
