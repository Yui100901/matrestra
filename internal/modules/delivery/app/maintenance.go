package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

// MaintenanceDelivery is a read-only projection. The caller has verified the
// selected SSH identities. Resolve project grants as the viewer, never as the
// deployment or schedule owner. Do not resolve secrets or contact machines.
func (s *Service) MaintenanceDelivery(ctx context.Context, tx *sql.Tx, a access.Subject, selected map[string]api.SSHBinding, start, end int64) ([]api.SSHMaintenanceWork, error) {
	if s.Project == nil || s.Use == nil || len(selected) == 0 {
		return nil, nil
	}
	v := maintenanceView{Service: s, viewer: a, selected: selected}
	if err := v.deployments(ctx, tx); err != nil {
		return nil, err
	}
	if err := v.backups(ctx, tx, start, end); err != nil {
		return nil, err
	}
	return v.items, nil
}

type maintenanceView struct {
	*Service
	viewer   access.Subject
	selected map[string]api.SSHBinding
	items    []api.SSHMaintenanceWork
}

func (v *maintenanceView) visible(ctx context.Context, tx *sql.Tx, project string, use api.ProjectUse, b api.SSHBinding) bool {
	current, ok := v.selected[use.Target]
	return ok && current == b && b.NodeID == use.Target && use.ProjectID == project &&
		use.Purpose == "AUTOMATE" && use.Field == "summary" && v.Use(ctx, tx, v.viewer, use) == nil
}

func (v *maintenanceView) deployments(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT project_id,id,revision,snapshot FROM delivery_targets p
 WHERE space_id=? AND removed=0 AND revision=(SELECT MAX(revision) FROM delivery_targets WHERE space_id=p.space_id AND id=p.id)
 ORDER BY project_id,id`, v.viewer.Space)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var project, id string
		var revision int64
		var raw []byte
		var dst destination
		if err = rows.Scan(&project, &id, &revision, &raw); err != nil {
			return err
		}
		if json.Unmarshal(raw, &dst) != nil || dst.Target.ID != id || dst.Target.ProjectID != project ||
			dst.Target.Revision != revision || dst.Target.Remove || !domain.ValidTarget(dst.Target.DeployConfig) ||
			dst.Target.Fingerprint != dst.Binding.Trusted.Fingerprint || dst.Target.CredentialVersion != dst.Binding.Version {
			continue
		}
		if binding, ok := v.selected[dst.Target.Machine.Target]; !ok || binding != dst.Binding {
			continue
		}
		p, err := v.authorize(ctx, tx, v.viewer, project, "delivery.artifacts")
		if err != nil || p.ID != project || !v.visible(ctx, tx, project, dst.Target.Machine, dst.Binding) {
			continue
		}
		item := api.SSHMaintenanceWork{ServerID: dst.Binding.NodeID, ProjectID: project, Project: sanitize.Redact(p.Name),
			Service: sanitize.Redact(dst.Target.Service), Kind: "deploy", Role: "target"}
		if err = v.releases(ctx, tx, dst, item); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (v *maintenanceView) releases(ctx context.Context, tx *sql.Tx, dst destination, item api.SSHMaintenanceWork) error {
	// Both tables use a global physical key. A hit alone is never evidence
	// that this viewer can see the release or even that it exists here.
	key := domain.Physical(dst.Target)
	var current []byte
	var busy string
	if err := tx.QueryRowContext(ctx, `SELECT (SELECT baseline FROM delivery_live WHERE physical=?),
 COALESCE((SELECT deployment FROM delivery_mutex WHERE physical=? AND space_id=?),'')`, key, key, v.viewer.Space).Scan(&current, &busy); err != nil {
		return err
	}
	var baseline api.DeployBaseline
	if len(current) != 0 && json.Unmarshal(current, &baseline) == nil {
		d, err := v.knownVersion(ctx, tx, deployment{Actor: v.viewer, Target: dst.Target}, baseline)
		if err != nil {
			return err
		}
		if d != nil && d.Machine.Binding == dst.Binding && d.Target.Service == dst.Target.Service {
			item.Status, item.ID, item.At = "active", d.ID, d.FinishedAt
			v.items = append(v.items, item)
		}
	}
	if busy == "" {
		return nil
	}
	d, err := loadDispatch(ctx, tx, v.viewer.Space, busy)
	if errors.Is(err, access.ErrConflict) {
		return nil
	}
	if err != nil {
		return err
	}
	if d.Input.ProjectID == item.ProjectID && d.Input.TargetID == dst.Target.ID && d.Target == dst.Target &&
		d.Machine.Binding == dst.Binding && (d.Status == "running" || d.Status == "review") {
		item.Status, item.ID, item.At = d.Status, d.ID, d.CreatedAt
		if d.Status == "running" && d.Phase == "queued" {
			item.Status = "queued"
		}
		v.items = append(v.items, item)
	}
	return nil
}
