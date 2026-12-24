package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/modules/ssh/transport"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// MonitorRevision validates a read-only probe, without opening a client.
func (s *Service) MonitorRevision(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (int64, error) {
	t, err := s.freeze(ctx, tx, a, id, "ssh.probe")
	return t.Binding.Revision, err
}

func (s *Service) Monitor(ctx context.Context, a access.Subject, id string, revision int64, guard func(context.Context, *sql.Tx) error) error {
	var t contract.Target
	err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if guard == nil {
			return access.ErrInvalid
		}
		if err := guard(ctx, tx); err != nil {
			return err
		}
		var err error
		t, err = s.freeze(ctx, tx, a, id, "ssh.probe")
		if err != nil {
			return err
		}
		if t.Binding.Revision != revision {
			return access.ErrConflict
		}
		return s.Audit(ctx, tx, a, "ssh.monitor", id)
	})
	if err != nil {
		return err
	}
	_, err = s.connect(ctx, a, t, "ssh.probe", guard, transport.KeepAlive)
	return err
}
