package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
)

func (s *Service) Audit(ctx context.Context) ([]api.AuditEntry, error) {
	out := []api.AuditEntry{}
	err := s.run(ctx, "audit.read", "platform.audit", func(ctx context.Context, tx *sql.Tx, a identity) error {
		list, err := s.bus.Recent(ctx, tx, a.space.ID)
		if err != nil {
			return err
		}
		for _, r := range list {
			out = append(out, api.AuditEntry{Subject: r.Subject, Target: r.Target, Action: r.Action, Outcome: r.Outcome, At: r.At})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
