package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

// Only executed changes can be linked. A preview or approval awaiting a
// decision is not a runtime change. Rebuild read access to this exact host.
func (s *Service) IncidentActivity(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (api.ServiceIncidentActivity, error) {
	var v api.ServiceIncidentActivity
	op, err := load(ctx, tx, a.Space, id)
	if err != nil {
		return v, err
	}
	if op.State == "preview" || op.State == "pending" || op.Host.TargetID == "" {
		return v, access.ErrDenied
	}
	switch op.Kind {
	case "start", "stop", "restart", "rename", "remove_container", "create", "recreate", "recover", "deploy", "restore":
	default:
		return v, access.ErrDenied
	}
	live, _, err := s.bind(ctx, tx, a, op.Host.ContainerTarget, "containers.read", api.GraphRef{}, false)
	if err != nil {
		return v, err
	}
	if live.Machine.Binding.SSHRef != op.Binding.Machine.Binding.SSHRef ||
		live.Host.Fingerprint != op.Host.Fingerprint || live.Host.Engine != op.Host.Engine {
		return v, access.ErrDenied
	}
	v.ID, v.Object, v.Actor, v.Status = op.ID, op.ProjectID, op.Applicant, op.State
	if v.Object == "" {
		v.Object = op.Host.TargetID
	}
	v.Name = sanitize.Redact(op.Name)
	if v.Name == "" {
		v.Name = "容器操作"
	}
	v.Kind, v.Origin = "container."+op.Kind, "manual"
	if op.RunID != "" {
		v.Origin = "workflow"
	}
	v.StartedAt, v.FinishedAt = op.CreatedAt, op.FinishedAt
	return v, nil
}

func (s *Service) IncidentChanges(ctx context.Context, tx *sql.Tx, a access.Subject, location api.ServiceAddress, host bool, from, to int64) ([]api.ServiceIncidentActivity, error) {
	if !host || location.Source != "ssh" || location.SourceRevision <= 0 {
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM containers_operations
 WHERE space_id=? AND state!='preview' AND (created_at BETWEEN ? AND ?
 OR json_extract(CAST(snapshot AS TEXT),'$.finishedAt') BETWEEN ? AND ?)
 AND json_extract(CAST(snapshot AS TEXT),'$.Binding.Machine.Binding.nodeId')=?
 AND json_extract(CAST(snapshot AS TEXT),'$.Binding.Machine.Binding.revision')=?`, a.Space, from, to, from, to, location.Target, location.SourceRevision)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.ServiceIncidentActivity
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		v, err := s.IncidentActivity(ctx, tx, a, id)
		if errors.Is(err, access.ErrDenied) || errors.Is(err, access.ErrConflict) {
			continue
		}
		if err != nil {
			return nil, err
		}
		v.Relation = "host"
		out = append(out, v)
	}
	return out, rows.Err()
}
