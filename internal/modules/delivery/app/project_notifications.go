package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

// Resolve from immutable source IDs, not from labels, step names or user
// supplied links. In particular, deploying a historical artifact alone does
// not prove that a previous deployment was restored.
func (s *Service) ProjectTaskResult(ctx context.Context, tx *sql.Tx, a access.Subject, v api.NotificationItem, provider string) (api.NotificationItem, string, error) {
	var empty api.NotificationItem
	var point string
	switch provider {
	case "delivery.shell":
		point = "delivery.build"
	case "delivery.deploy":
		point = "delivery.artifacts"
	case "delivery.protection":
		point = protect
	default:
		return empty, "", access.ErrDenied
	}
	p, err := s.authorize(ctx, tx, a, v.ProjectID, point)
	if err != nil {
		return empty, "", err
	}
	if p.Retired || p.ID != v.ProjectID {
		return empty, "", access.ErrDenied
	}
	scope := contract.Scope(p.ID)
	stamp, err := s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: "projects.read", Target: scope}, access.ObjectCheck{Point: "delivery.read", Target: scope}, access.ObjectCheck{Point: point, Target: scope})
	if err != nil {
		return empty, "", err
	}
	v.Name = sanitize.Redact(p.Name)
	switch provider {
	case "delivery.shell":
		var run string
		var k buildKey
		err := tx.QueryRowContext(ctx, `SELECT status,project_id,json_extract(CAST(result AS TEXT),'$.profileId'),
 json_extract(CAST(result AS TEXT),'$.nodeId'),json_extract(CAST(result AS TEXT),'$.runId') FROM delivery_builds
 WHERE space_id=? AND id=? AND project_id=? AND id=json_extract(CAST(result AS TEXT),'$.id')
 AND project_id=json_extract(CAST(result AS TEXT),'$.projectId')`, a.Space, v.Target, p.ID).
			Scan(&v.Kind, &k.project, &k.profile, &k.node, &run)
		if err != nil {
			return empty, "", err
		}
		if run == "" || run != v.RunID {
			return empty, "", access.ErrDenied
		}
		if _, err = s.buildName(ctx, tx, a, k); err != nil {
			return empty, "", err
		}
		v.AttemptID = v.Target
	case "delivery.deploy":
		d, err := loadDispatch(ctx, tx, a.Space, v.Target)
		if err != nil {
			return empty, "", err
		}
		if d.RunID == "" || d.RunID != v.RunID || d.JobID != v.Target || d.Input.ProjectID != p.ID {
			return empty, "", access.ErrDenied
		}
		if _, err = s.incidentDeployment(ctx, tx, a, d); err != nil {
			return empty, "", err
		}
		v.Kind, v.AttemptID = d.Status, v.Target
		if v.Stage == "rollback" {
			if err := verifyPreviousRelease(ctx, tx, d); err != nil {
				return empty, "", err
			}
			v.Kind = "version_restored"
		}
	case "delivery.protection":
		intent, err := readIntent(tx.QueryRowContext(ctx, `SELECT snapshot,status,finished_at,reason FROM delivery_protection_jobs WHERE space_id=? AND project_id=? AND id=?`, a.Space, p.ID, v.Target))
		if err != nil {
			return empty, "", err
		}
		k := intent.Scope
		if k.Space != a.Space || k.Project != p.ID || intent.Job.ID != v.Target || intent.Job.Trigger != "schedule" || intent.Job.FinishedAt <= 0 {
			return empty, "", access.ErrDenied
		}
		if _, err := k.version(ctx, tx); err != nil {
			return empty, "", err
		}
		policy, _, _, err := k.policy(ctx, tx)
		if err != nil {
			return empty, "", err
		}
		if policy.Config.Revision == 0 {
			return empty, "", access.ErrDenied
		}
		v.Service, v.At, v.Kind = k.Service, intent.Job.FinishedAt, intent.Job.Status
	}
	return v, stamp, nil
}
