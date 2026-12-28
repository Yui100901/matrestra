package app

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/protection"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

func (v *maintenanceView) backups(ctx context.Context, tx *sql.Tx, start, end int64) error {
	rows, err := tx.QueryContext(ctx, `SELECT project_id,service,revision FROM delivery_protection
 WHERE space_id=? AND stale=0 ORDER BY project_id,service`, v.viewer.Space)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		k := protectionScope{Space: v.viewer.Space}
		var revision int64
		if err = rows.Scan(&k.Project, &k.Service, &revision); err != nil {
			return err
		}
		project, err := v.authorize(ctx, tx, v.viewer, k.Project, protect)
		if err != nil || project.ID != k.Project {
			continue
		}
		p, next, stale, err := k.policy(ctx, tx)
		if errors.Is(err, access.ErrConflict) || stale || err == nil && p.Config.Revision != revision {
			continue
		}
		if err != nil {
			return err
		}
		rev, err := k.version(ctx, tx)
		if errors.Is(err, access.ErrConflict) || err == nil && rev != p.Access.ServiceRevision {
			continue
		}
		if err != nil {
			return err
		}
		item := api.SSHMaintenanceWork{ProjectID: k.Project, Project: sanitize.Redact(project.Name),
			Service: sanitize.Redact(k.Service), Kind: "backup", Status: "configured"}
		if next > 0 && p.Config.Cron != "" {
			item.Status, item.At = "scheduled", next
			due := next
			if start > next {
				due, _ = protection.Next(p.Config, time.UnixMilli(start-1))
			}
			if due >= start && due < end {
				item.WindowAt = due
			}
		}
		v.machineRole(ctx, tx, item, "source", p.Config.Source.Machine, p.Access.Source.Binding)
		v.machineRole(ctx, tx, item, "storage", p.Config.Storage, p.Access.Storage.Binding)
		if p.Config.Verify != nil {
			item.Kind, item.Status, item.At, item.WindowAt = "verify", "configured", 0, 0
			v.machineRole(ctx, tx, item, "verify", p.Config.Verify.Machine, p.Access.Verify.Binding)
		}
		if err = v.protectionJob(ctx, tx, k, p, item); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (v *maintenanceView) machineRole(ctx context.Context, tx *sql.Tx, item api.SSHMaintenanceWork, role string, use api.ProjectUse, binding api.SSHBinding) {
	if v.visible(ctx, tx, item.ProjectID, use, binding) {
		item.ServerID, item.Role = binding.NodeID, role
		v.items = append(v.items, item)
	}
}

func (v *maintenanceView) protectionJob(ctx context.Context, tx *sql.Tx, k protectionScope, p protectionPolicy, item api.SSHMaintenanceWork) error {
	// At most one queued/running intent per service. A restore check or
	// cleanup uses the copy's original storage, not today's destination.
	job, err := readIntent(tx.QueryRowContext(ctx, `SELECT snapshot,status,finished_at,reason FROM delivery_protection_jobs
 WHERE space_id=? AND project_id=? AND service=? AND status IN ('queued','running')`, k.Space, k.Project, k.Service))
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if job.Actor.Space != k.Space || job.Scope != k || job.Revision != p.Config.Revision ||
		job.Access.ServiceRevision != p.Access.ServiceRevision || job.Access.Source.Binding != p.Access.Source.Binding ||
		job.Access.Storage.Binding != p.Access.Storage.Binding || job.Access.Verify.Binding != p.Access.Verify.Binding {
		return nil
	}
	item.ID, item.Kind, item.Status, item.At, item.WindowAt = job.Job.ID, job.Job.Kind, job.Job.Status, job.Job.CreatedAt, 0
	switch job.Job.Kind {
	case "backup":
		v.machineRole(ctx, tx, item, "source", p.Config.Source.Machine, job.Access.Source.Binding)
		v.machineRole(ctx, tx, item, "storage", p.Config.Storage, job.Access.Storage.Binding)
	case "verify", "cleanup":
		point, err := k.point(ctx, tx, job.Job.CopyID, retention{})
		if errors.Is(err, access.ErrConflict) {
			return nil
		}
		if err != nil {
			return err
		}
		if point.Storage.ProjectID != k.Project || point.Binding != job.Original.Binding {
			return nil
		}
		v.machineRole(ctx, tx, item, "storage", point.Storage, point.Binding)
		if job.Job.Kind == "verify" && p.Config.Verify != nil {
			v.machineRole(ctx, tx, item, "verify", p.Config.Verify.Machine, job.Access.Verify.Binding)
		}
	}
	return nil
}
