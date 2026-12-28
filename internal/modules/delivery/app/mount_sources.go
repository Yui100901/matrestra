package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"path"
	"regexp"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

var mountPart = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,95}$`)

// Keep workspace evidence private to the stored receipt. A new default
// root is not evidence of where an older build ran.
func workspaceStamp(root string) string {
	sum := sha256.Sum256([]byte(root))
	return hex.EncodeToString(sum[:])
}

func buildReceipt(result api.BuildResult, root string) ([]byte, error) {
	return json.Marshal(struct {
		api.BuildResult
		WorkspaceStamp string `json:"workspaceStamp"`
	}{result, workspaceStamp(root)})
}

// MountSources uses only current, authorized machine bindings. Never walk a
// shared deployment root, a whole project workspace, or the instance's blob
// store. A slot and its payload are separate, non-additive registrations.
func (s *Service) MountSources(ctx context.Context, tx *sql.Tx, a access.Subject, b api.SSHBinding) (contract.MountSources, error) {
	var out contract.MountSources
	if s.Project == nil || s.Use == nil || s.Bus.Require(ctx, tx, "delivery") != nil {
		return out, nil
	}
	view := maintenanceView{Service: s, viewer: a, selected: map[string]api.SSHBinding{b.NodeID: b}}
	if err := view.deploymentSources(ctx, tx, b, &out); err != nil {
		return contract.MountSources{}, err
	}
	if err := view.workspaceSources(ctx, tx, b, &out); err != nil {
		return contract.MountSources{}, err
	}
	return out, nil
}

func (v *maintenanceView) deploymentSources(ctx context.Context, tx *sql.Tx, b api.SSHBinding, out *contract.MountSources) error {
	rows, err := tx.QueryContext(ctx, `SELECT d.id,d.project_id,d.snapshot,t.snapshot FROM delivery_deployments d
 JOIN delivery_targets t ON t.space_id=d.space_id AND t.project_id=d.project_id
 AND t.id=json_extract(CAST(d.snapshot AS TEXT),'$.input.targetId')
 WHERE d.space_id=? AND t.removed=0
 AND t.revision=(SELECT MAX(revision) FROM delivery_targets WHERE space_id=t.space_id AND id=t.id)
 AND json_extract(CAST(t.snapshot AS TEXT),'$.Target.machine.target')=?
 ORDER BY d.created_at DESC,d.id`, v.viewer.Space, b.NodeID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, project string
		var raw, current []byte
		if err := rows.Scan(&id, &project, &raw, &current); err != nil {
			return err
		}
		var d deployment
		var dst destination
		if json.Unmarshal(current, &dst) != nil || json.Unmarshal(raw, &d) != nil ||
			d.Actor.Space != v.viewer.Space || d.ID != id || !mountPart.MatchString(id) || d.Input.ProjectID != project ||
			d.Target.ID != d.Input.TargetID || d.Target.ProjectID != project || d.Target.Service != dst.Target.Service ||
			d.Target.ID != dst.Target.ID || d.Target.Machine != dst.Target.Machine || d.Target.Path != dst.Target.Path ||
			d.Machine.Binding != b || dst.Binding != b || dst.Target.Remove || !domain.ValidTarget(dst.Target.DeployConfig) ||
			d.Target.Fingerprint != b.Trusted.Fingerprint || dst.Target.Fingerprint != b.Trusted.Fingerprint ||
			d.Target.Path != path.Join(dst.Policy.Root, d.Target.Service) || !path.IsAbs(d.Target.Path) {
			continue
		}
		p, err := v.authorize(ctx, tx, v.viewer, project, "delivery.artifacts")
		if err != nil || p.Retired || p.ID != project || !v.visible(ctx, tx, project, d.Target.Machine, dst.Binding) {
			continue
		}
		live, _, err := v.destination(ctx, tx, v.viewer, dst.Target.DeployConfig)
		if err != nil || live != dst {
			continue
		}
		if len(out.Objects) >= 96 {
			out.Limited = true
			break
		}
		slot := path.Join(d.Target.Path, "versions", id)
		item := api.SSHMountObject{Kind: "deployment", ProjectID: p.ID, Project: sanitize.Redact(p.Name),
			Environment: d.Target.Machine.Environment, Service: d.Target.Service, Name: sanitize.Redact(d.Target.Name), Deployment: id, Referenced: true}
		out.Objects = append(out.Objects, contract.MountSource{Item: item, Paths: []string{slot}})
		if d.Artifact.ProjectID == p.ID && d.Input.ArtifactID == d.Artifact.ID && mountPart.MatchString(d.Artifact.ID) && d.Artifact.Bytes >= 0 {
			item.Kind, item.Name, item.Artifact, item.LogicalBytes = "artifact", sanitize.Redact(d.Artifact.Product.Name), d.Artifact.ID, &d.Artifact.Bytes
			out.Objects = append(out.Objects, contract.MountSource{Item: item, Paths: []string{path.Join(slot, "payload")}})
		}
	}
	return rows.Err()
}

// Custom workspaces live under <root>/<project>/<run>-<random digits>.
// The /tmp fallback has no authenticated run prefix. Do not enumerate it.
func (v *maintenanceView) workspaceSources(ctx context.Context, tx *sql.Tx, b api.SSHBinding, out *contract.MountSources) error {
	rows, err := tx.QueryContext(ctx, `SELECT d.id,d.project_id,json_extract(CAST(d.result AS TEXT),'$.runId'),p.snapshot,
 coalesce(json_extract(CAST(d.result AS TEXT),'$.workspaceStamp'),'')
 FROM delivery_builds d JOIN delivery_profiles p ON p.space_id=d.space_id AND p.project_id=d.project_id
 AND p.id=json_extract(CAST(d.result AS TEXT),'$.profileId')
 AND p.revision=json_extract(CAST(d.result AS TEXT),'$.profileRevision')
 WHERE d.space_id=? AND json_extract(CAST(d.result AS TEXT),'$.nodeId')=?
 AND p.revision=(SELECT MAX(revision) FROM delivery_profiles WHERE space_id=p.space_id AND id=p.id)
 AND coalesce(json_extract(CAST(d.result AS TEXT),'$.runId'),'')!=''
 ORDER BY d.started_at DESC,d.id`, v.viewer.Space, b.NodeID)
	if err != nil {
		return err
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var id, project, run, stamp string
		var raw []byte
		if err := rows.Scan(&id, &project, &run, &raw, &stamp); err != nil {
			return err
		}
		var f profile
		if !mountPart.MatchString(id) || !mountPart.MatchString(project) || !mountPart.MatchString(run) ||
			json.Unmarshal(raw, &f) != nil || f.Definition.ProjectID != project || f.Binding != b {
			continue
		}
		m := f.Definition.Machine
		p, err := v.authorize(ctx, tx, v.viewer, project, "delivery.build")
		if err != nil || p.ID != project || p.Retired || !v.visible(ctx, tx, project, m, b) {
			continue
		}
		live, err := v.builder(ctx, tx, v.viewer, m)
		if err != nil || live.Binding != b {
			continue
		}
		settings, err := runtimeSettings(ctx, tx, v.viewer.Space, p.ID)
		if err != nil {
			return err
		}
		root := settings.Effective.WorkspaceRoot
		if !domain.WorkspaceRoot(root) {
			continue
		}
		item := contract.MountSource{Item: api.SSHMountObject{Kind: "workspace", ProjectID: p.ID, Project: sanitize.Redact(p.Name),
			Environment: m.Environment, Name: sanitize.Redact(f.Definition.Name), BuildID: id}}
		key := path.Join(project, run)
		if stamp == "" || workspaceStamp(root) != stamp {
			item.Item.State = "unverified"
			key = path.Join(project, m.Environment, "unverified")
		} else if root == "/tmp" {
			item.Item.State = "temporary"
			key = path.Join(project, m.Environment, "temporary")
		} else {
			item.Paths = []string{path.Join(root, project)}
			item.WorkspaceRun = run
		}
		if seen[key] {
			continue
		}
		if len(seen) >= 32 {
			out.Limited = true
			break
		}
		seen[key] = true
		out.Objects = append(out.Objects, item)
	}
	return rows.Err()
}
