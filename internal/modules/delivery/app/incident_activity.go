package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

// A task reference can be supplied by another operator. Resolve project,
// profile and live machine access just as the original detail page does.
func (s *Service) IncidentBuild(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (api.ServiceIncidentActivity, error) {
	var v api.ServiceIncidentActivity
	var k buildKey
	err := tx.QueryRowContext(ctx, `SELECT id,project_id,status,
 json_extract(CAST(result AS TEXT),'$.profileId'),json_extract(CAST(result AS TEXT),'$.nodeId'),
 json_extract(CAST(result AS TEXT),'$.actor'),json_extract(CAST(result AS TEXT),'$.startedAt'),
 json_extract(CAST(result AS TEXT),'$.finishedAt')
 FROM delivery_builds WHERE space_id=? AND id=? AND id=json_extract(CAST(result AS TEXT),'$.id')
 AND project_id=json_extract(CAST(result AS TEXT),'$.projectId')`, a.Space, id).Scan(
		&v.ID, &k.project, &v.Status, &k.profile, &k.node, &v.Actor, &v.StartedAt, &v.FinishedAt)
	if err != nil {
		return api.ServiceIncidentActivity{}, err
	}
	name, err := s.buildName(ctx, tx, a, k)
	if err != nil {
		return api.ServiceIncidentActivity{}, err
	}
	v.Kind, v.Origin, v.Name, v.Object = "build", "workflow", sanitize.Redact(name), k.project
	return v, nil
}

func (s *Service) incidentDeployment(ctx context.Context, tx *sql.Tx, a access.Subject, d deployment) (api.ServiceIncidentActivity, error) {
	var v api.ServiceIncidentActivity
	if d.Actor.Space != a.Space || d.Target.ProjectID != d.Input.ProjectID || d.Input.TargetID != d.Target.ID ||
		d.Target.Machine.ProjectID != d.Input.ProjectID || s.Use == nil {
		return v, access.ErrDenied
	}
	p, err := s.authorize(ctx, tx, a, d.Input.ProjectID, "delivery.artifacts")
	if err != nil {
		return v, err
	}
	if s.Use(ctx, tx, a, d.Target.Machine) != nil {
		return v, access.ErrDenied
	}
	v.ID, v.Object, v.Status, v.Actor = d.ID, d.Input.ProjectID, d.Status, d.Actor.Member
	v.StartedAt, v.FinishedAt = d.CreatedAt, d.FinishedAt
	v.Kind, v.Name, v.Origin = "deploy", sanitize.Redact(p.Name+" · "+d.Target.Name), "manual"
	if d.RunID != "" {
		v.Origin = "workflow"
	}
	return v, nil
}

func (s *Service) IncidentDeployment(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (api.ServiceIncidentActivity, error) {
	d, err := loadDispatch(ctx, tx, a.Space, id)
	if err != nil {
		return api.ServiceIncidentActivity{}, err
	}
	return s.incidentDeployment(ctx, tx, a, d)
}

// Exact address matches require a currently attached target for that
// project/service key. A deleted or reused target must not link old runs.
func matchesService(ctx context.Context, tx *sql.Tx, space string, d deployment, location api.ServiceAddress) (bool, error) {
	dst, err := loadDestination(ctx, tx, space, d.Target.ID)
	if errors.Is(err, access.ErrConflict) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if dst.Target.ProjectID != d.Input.ProjectID || dst.Target.Service != d.Target.Service ||
		dst.Target.Machine.Target != d.Target.Machine.Target || dst.Target.Fingerprint != d.Target.Fingerprint {
		return false, nil
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, "SELECT profile FROM delivery_services WHERE space_id=? AND project_id=? AND service=? AND removed=0",
		space, d.Input.ProjectID, d.Target.Service).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var p serviceProfile
	if err = json.Unmarshal(raw, &p); err != nil {
		return false, err
	}
	return slices.ContainsFunc(p.Addresses, func(addr api.ProjectServiceAddress) bool { return addr.URL == location.Target }), nil
}

// A workflow ID is passed only to an in-process adapter that independently
// checks graph visibility before returning its own public summary.
func (s *Service) IncidentChanges(ctx context.Context, tx *sql.Tx, a access.Subject, location api.ServiceAddress, host bool, from, to int64, emit func(api.ServiceIncidentActivity, string)) error {
	address := location.Source == "http" || location.Source == "https"
	if !address && !(host && location.Source == "ssh" && location.SourceRevision > 0) {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,snapshot FROM delivery_deployments
 WHERE space_id=? AND (created_at BETWEEN ? AND ? OR json_extract(CAST(snapshot AS TEXT),'$.finishedAt') BETWEEN ? AND ?)`, a.Space, from, to, from, to)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var id string
		if err := rows.Scan(&id, &raw); err != nil {
			return err
		}
		var d deployment
		if err := json.Unmarshal(raw, &d); err != nil {
			return err
		}
		if d.ID != id {
			continue
		}
		if !address && (d.Target.Machine.Target != location.Target || d.Machine.Binding.NodeID != location.Target ||
			d.Machine.Binding.Revision != location.SourceRevision) {
			continue
		}
		v, err := s.incidentDeployment(ctx, tx, a, d)
		if errors.Is(err, access.ErrDenied) || errors.Is(err, access.ErrConflict) {
			continue
		}
		if err != nil {
			return err
		}
		v.Relation = "host"
		if address {
			ok, err := matchesService(ctx, tx, a.Space, d, location)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			v.Relation = "address"
		}
		emit(v, d.RunID)
	}
	return rows.Err()
}
