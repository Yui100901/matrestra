package app

import (
	"context"
	"database/sql"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// IncidentInbox presents the last handoff, not the last note. A later
// transfer, recovery, address retirement or permission loss removes the item.
// Handoffs back to the same person get their own read receipt.
func (s *Service) IncidentInbox(ctx context.Context, tx *sql.Tx, a access.Subject, p api.NotificationSubscription, emit func(api.NotificationItem)) error {
	if a.Person == "" {
		return access.ErrDenied
	}
	read, err := s.ScopeFilter(ctx, tx, "services.read")
	if err != nil {
		return err
	}
	manage, err := s.ScopeFilter(ctx, tx, "services.manage")
	if err != nil {
		return err
	}
	if !p.Incidents {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT i.service_id,i.id,r.name,h.revision,h.at
 FROM service_incidents i
 JOIN service_records r ON r.space_id=i.space_id AND r.id=i.service_id
 JOIN service_case_history h ON h.space_id=i.space_id AND h.incident_id=i.id
 WHERE i.space_id=? AND i.closed_at=0 AND h.action='transfer' AND h.owner=?
 AND NOT EXISTS (SELECT 1 FROM service_case_history later
 WHERE later.space_id=h.space_id AND later.incident_id=h.incident_id
 AND later.revision>h.revision AND later.action IN ('claim','transfer','review'))
 ORDER BY h.at DESC,i.id`, a.Space, a.Member)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		v := api.NotificationItem{Source: "incidents", Kind: "assigned", Level: "warning"}
		var revision int64
		if err := rows.Scan(&v.Target, &v.IncidentID, &v.Name, &revision, &v.At); err != nil {
			return err
		}
		scope := contract.Scope(v.Target)
		if read(scope) && manage(scope) {
			v.ID = v.IncidentID + "." + strconv.FormatInt(revision, 10)
			emit(v)
		}
	}
	return rows.Err()
}
