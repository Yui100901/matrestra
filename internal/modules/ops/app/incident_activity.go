package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

// Decode only the identity and policy fields used by Detail. Definitions,
// command payloads, credentials and outputs are never projected into services.
type incidentRun struct {
	Summary api.OpsSummary
	Frozen  struct {
		Actor  access.Subject
		Change struct {
			Definition struct {
				Nodes            []string
				Kind, RestoreRun string
			}
		}
		Targets []struct {
			Node            string
			BindingRevision int64
		}
		Hosts []struct{ Binding struct{ NodeID string } }
	}
}

func (s *Service) incidentRun(ctx context.Context, tx *sql.Tx, a access.Subject, allow access.Filter, r incidentRun) (api.ServiceIncidentActivity, error) {
	var v api.ServiceIncidentActivity
	m := r.Summary
	d := r.Frozen.Change.Definition
	if m.Member != a.Member || r.Frozen.Actor.Space != a.Space || r.Frozen.Actor.Member != a.Member ||
		len(d.Nodes) == 0 || !visible(allow, api.OpsDefinition{Nodes: d.Nodes}) {
		return v, access.ErrDenied
	}
	if m.HostNode != "" {
		if err := s.readHost(ctx, tx, a, m.HostNode); err != nil {
			return v, err
		}
		if len(r.Frozen.Hosts) != 1 || r.Frozen.Hosts[0].Binding.NodeID != m.HostNode {
			return v, access.ErrDenied
		}
	}
	if d.Kind == "read" {
		read, err := s.ScopeFilter(ctx, tx, "ops.file_read")
		if err != nil || !visible(read, api.OpsDefinition{Nodes: d.Nodes}) {
			return v, access.ErrDenied
		}
	}
	v.ID, v.Actor, v.Name, v.Kind, v.Status = m.ID, m.Member, sanitize.Redact(m.Name), d.Kind, m.Status
	if d.RestoreRun != "" {
		v.Kind = "restore"
	}
	v.Origin = "manual"
	if m.Due > 0 {
		v.Origin = "scheduled"
	}
	v.StartedAt = m.StartedAt
	if m.Status != "running" && m.Status != "paused" && m.Status != "review" {
		v.FinishedAt = m.UpdatedAt
	}
	return v, nil
}

func (s *Service) IncidentActivity(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (api.ServiceIncidentActivity, error) {
	allow, err := s.ScopeFilter(ctx, tx, "ops.read")
	if err != nil {
		return api.ServiceIncidentActivity{}, err
	}
	r, err := read[incidentRun](tx.QueryRowContext(ctx, "SELECT snapshot FROM ops_runs WHERE space_id=? AND member=? AND id=?", a.Space, a.Member, id))
	if err != nil {
		return api.ServiceIncidentActivity{}, err
	}
	return s.incidentRun(ctx, tx, a, allow, r)
}

func (s *Service) IncidentChanges(ctx context.Context, tx *sql.Tx, a access.Subject, location api.ServiceAddress, host bool, from, to int64) ([]api.ServiceIncidentActivity, error) {
	if !host || location.Source != "ssh" || location.SourceRevision <= 0 {
		return nil, nil
	}
	if err := s.readHost(ctx, tx, a, location.Target); err != nil {
		return nil, err
	}
	allow, err := s.ScopeFilter(ctx, tx, "ops.read")
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT snapshot FROM ops_runs
 WHERE space_id=? AND member=? AND (started_at BETWEEN ? AND ?
 OR json_extract(CAST(snapshot AS TEXT),'$.Summary.updatedAt') BETWEEN ? AND ?)`, a.Space, a.Member, from, to, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.ServiceIncidentActivity
	for rows.Next() {
		r, err := read[incidentRun](rows)
		if err != nil {
			return nil, err
		}
		d := r.Frozen.Change.Definition
		if d.Kind == "read" || !slices.Contains(d.Nodes, location.Target) {
			continue
		}
		matches := false
		for _, t := range r.Frozen.Targets {
			if t.Node == location.Target && t.BindingRevision == location.SourceRevision {
				matches = true
				break
			}
		}
		if !matches {
			continue
		}
		v, err := s.incidentRun(ctx, tx, a, allow, r)
		if errors.Is(err, access.ErrDenied) {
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
