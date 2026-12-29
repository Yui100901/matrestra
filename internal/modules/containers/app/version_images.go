package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// VersionImages returns only expectations owned by this exact deployment
// target. A receipt is never evidence of what is running now.
func (s *Service) VersionImages(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.ContainerTarget) (api.ContainerHost, []api.VersionImage, error) {
	b, _, err := s.bind(ctx, tx, a, ref, "containers.read", api.GraphRef{}, false)
	if err != nil {
		return api.ContainerHost{}, nil, err
	}
	var images []api.VersionImage
	seen := map[string]bool{}
	owns := func(o operation) bool {
		return o.Host.ContainerTarget == ref && o.Host.Engine == b.Host.Engine && o.Host.Fingerprint == b.Host.Fingerprint && o.State == "success"
	}
	stacks, err := tx.QueryContext(ctx, "SELECT name FROM containers_stacks WHERE space_id=? AND project_id=? AND engine=? AND target_id=? AND stage=? ORDER BY name", a.Space, ref.ProjectID, b.Host.Engine, ref.TargetID, b.Host.Stage)
	if err != nil {
		return b.Host, nil, err
	}
	defer stacks.Close()
	for stacks.Next() {
		var stack string
		if err := stacks.Scan(&stack); err != nil {
			return b.Host, nil, err
		}
		op, instances, err := currentStack(ctx, tx, b, stack)
		if err != nil {
			return b.Host, nil, err
		}
		o, err := load(ctx, tx, a.Space, op)
		if err != nil {
			return b.Host, nil, err
		}
		if !owns(o) || o.Kind != "compose" || o.Name != stack || o.Compose == nil {
			continue
		}
		for _, instance := range instances {
			if seen[instance.Name] || !domain.ContainerID.MatchString(instance.ID) || !domain.Name.MatchString(instance.Name) || !domain.Digest(instance.Image) {
				return b.Host, nil, access.ErrConflict
			}
			seen[instance.Name] = true
			images = append(images, api.VersionImage{Operation: op, Stack: stack, Service: instance.Service, Name: instance.Name, Expected: instance.Image})
		}
	}
	if err := stacks.Err(); err != nil {
		return b.Host, nil, err
	}
	// Ignore older successes for the same name, even when a failed attempt
	// ran more recently. A managed stack takes precedence over a past deploy.
	rows, err := tx.QueryContext(ctx, `SELECT id,json_extract(CAST(snapshot AS TEXT),'$.name') FROM containers_operations
 WHERE space_id=? AND project_id=? AND state='success'
 AND json_extract(CAST(snapshot AS TEXT),'$.kind')='deploy'
 AND json_extract(CAST(snapshot AS TEXT),'$.host.targetId')=?
 AND json_extract(CAST(snapshot AS TEXT),'$.host.engine')=?
 ORDER BY created_at DESC,rowid DESC`, a.Space, ref.ProjectID, ref.TargetID, b.Host.Engine)
	if err != nil {
		return b.Host, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return b.Host, nil, err
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		o, err := load(ctx, tx, a.Space, id)
		if err != nil {
			return b.Host, nil, err
		}
		if !owns(o) || o.Kind != "deploy" || o.Name != name || !domain.Name.MatchString(name) || !domain.ContainerID.MatchString(o.ContainerID) || !domain.Digest(o.Image) {
			continue
		}
		images = append(images, api.VersionImage{Operation: id, Name: name, Expected: o.Image})
	}
	return b.Host, images, rows.Err()
}
