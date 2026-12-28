package app

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// A subscription is a delivery preference only. Authorize the active project
// again before exposing the service, event, count or destination link.
func (s *Service) ExternalInbox(ctx context.Context, tx *sql.Tx, a access.Subject, p api.NotificationSubscription, emit func(api.NotificationItem)) error {
	if _, err := s.ScopeFilter(ctx, tx, "delivery.artifacts"); err != nil {
		return err
	}
	if !p.ExternalJobs {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT j.id,j.project_id,j.service,d.name,j.name,j.zone,n.due,n.kind,n.at
 FROM delivery_external_notices n JOIN delivery_external_jobs j ON j.id=n.job_id
 JOIN delivery_services d ON d.space_id=j.space_id AND d.project_id=j.project_id AND d.service=j.service
 WHERE n.member_id=? AND j.space_id=? AND j.retired=0 AND d.removed=0 ORDER BY n.at DESC`, a.Member, a.Space)
	if err != nil {
		return err
	}
	defer rows.Close()
	names := map[string]string{}
	for rows.Next() {
		v := api.NotificationItem{Source: "externalJobs", Level: "failure"}
		var service, name string
		if err := rows.Scan(&v.Target, &v.ProjectID, &v.Service, &service, &name, &v.TimeZone, &v.Due, &v.Kind, &v.At); err != nil {
			return err
		}
		project, checked := names[v.ProjectID]
		if !checked {
			q, err := s.authorize(ctx, tx, a, v.ProjectID, "delivery.artifacts")
			if err != nil && !errors.Is(err, access.ErrDenied) && !errors.Is(err, access.ErrConflict) {
				return err
			}
			if err == nil && !q.Retired {
				project = q.Name
			}
			names[v.ProjectID] = project
		}
		if project == "" {
			continue
		}
		v.Name = project + " · " + service + " · " + name
		v.ID = strconv.FormatInt(v.Due, 10)
		if v.Kind == "recovered" {
			v.Level = "normal"
		}
		emit(v)
	}
	return rows.Err()
}
