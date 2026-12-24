package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// DispatchResource fans a committed observation out to matching rules. The
// provider knows neither the rule identity nor the project consuming it.
// Project roles and graph permissions are checked again by ResourceEvent.
func (s *Service) DispatchResource(ctx context.Context, tx *sql.Tx, v contract.Sample, allow func(access.Subject) error) error {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM engine_rules
 WHERE space_id=? AND enabled=1 AND source='RESOURCE_EVENT' AND enabled_at<=?
 AND json_extract(CAST(spec AS TEXT),'$.project.target')=?
 AND json_extract(CAST(spec AS TEXT),'$.project.field')=?
 AND json_extract(CAST(spec AS TEXT),'$.issuer')=?
 AND json_extract(CAST(spec AS TEXT),'$.event')=? ORDER BY id`, v.Space, v.At, v.Resource.Target, v.Resource.Field, v.Issuer, v.Event)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		r, err := readRule(ctx, tx, v.Space, id)
		if err != nil {
			return err
		}
		use := r.Spec.Project
		if use.TargetRevision != v.Resource.TargetRevision || use.Capability != v.Resource.Capability {
			continue
		}
		if err := allow(r.actor); err != nil {
			if errors.Is(err, access.ErrDenied) {
				continue
			}
			return err
		}
		sample := v
		sample.Rule, sample.Resource = r.RuleRef, use
		if _, err := s.ResourceEvent(ctx, tx, sample); err != nil {
			return err
		}
	}
	return nil
}
