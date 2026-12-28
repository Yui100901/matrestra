package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

// External jobs have no server identity. A nearby outage is related only by
// an exact current project service URL, never by host, title or time alone.
func (s *Service) ExternalChanges(ctx context.Context, tx *sql.Tx, a access.Subject, location api.ServiceAddress, _ bool, from, to int64) ([]api.ServiceIncidentActivity, error) {
	items := []api.ServiceIncidentActivity{}
	if location.Target == "" || location.Source != "http" && location.Source != "https" {
		return items, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT j.id,j.project_id,j.service,d.name,d.profile,j.name,c.due,c.abnormal_at,c.deadline,c.recovered_at
 FROM delivery_external_jobs j JOIN delivery_external_cycles c ON c.job_id=j.id
 JOIN delivery_services d ON d.space_id=j.space_id AND d.project_id=j.project_id AND d.service=j.service
 WHERE j.space_id=? AND j.retired=0 AND d.removed=0 AND c.abnormal_at>0
 AND (c.abnormal_at BETWEEN ? AND ? OR c.recovered_at BETWEEN ? AND ?)`, a.Space, from, to, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	visible := map[string]bool{}
	for rows.Next() {
		var id, service, name string
		var raw []byte
		var due, deadline int64
		var v api.ServiceIncidentActivity
		if err := rows.Scan(&id, &v.Object, &v.Service, &service, &raw, &name, &due, &v.StartedAt, &deadline, &v.FinishedAt); err != nil {
			return nil, err
		}
		allowed, checked := visible[v.Object]
		if !checked {
			p, err := s.authorize(ctx, tx, a, v.Object, "delivery.artifacts")
			if err != nil && !errors.Is(err, access.ErrDenied) && !errors.Is(err, access.ErrConflict) {
				return nil, err
			}
			allowed = err == nil && !p.Retired
			visible[v.Object] = allowed
		}
		if !allowed {
			continue
		}
		var profile serviceProfile
		if err := json.Unmarshal(raw, &profile); err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(profile.Addresses, func(addr api.ProjectServiceAddress) bool { return addr.URL == location.Target }) {
			continue
		}
		v.ID = id + "." + strconv.FormatInt(due, 10)
		v.Relation, v.Kind, v.Origin = "address", "external", "scheduled"
		v.Name = sanitize.Redact(service + " · " + name)
		v.Status = "failed"
		if v.StartedAt >= deadline {
			v.Status = "missed"
		}
		if v.FinishedAt > to {
			v.FinishedAt = 0
		}
		if v.FinishedAt > 0 {
			v.Status = "recovered"
		}
		items = append(items, v)
	}
	return items, rows.Err()
}
