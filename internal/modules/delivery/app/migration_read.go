package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func loadMigration(ctx context.Context, tx *sql.Tx, space string, ref api.MigrationRef) (api.JobMigration, error) {
	var item api.JobMigration
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT snapshot FROM delivery_migrations WHERE space_id=? AND project_id=? AND id=?
 AND (?=0 OR revision=?) ORDER BY revision DESC LIMIT 1`, space, ref.ProjectID, ref.ID, ref.Revision, ref.Revision).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return item, access.ErrConflict
	}
	if err != nil {
		return item, err
	}
	if json.Unmarshal(raw, &item) != nil || item.ID != ref.ID || item.ProjectID != ref.ProjectID {
		return api.JobMigration{}, access.ErrConflict
	}
	return item, nil
}

func (s *Service) Migrations(ctx context.Context, q api.MigrationQuery) (api.MigrationPage, error) {
	out := api.MigrationPage{Items: []api.JobMigration{}}
	err := s.LocalRead(ctx, "delivery.migrations", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if q.Offset < 0 {
			return access.ErrInvalid
		}
		if _, err := s.authorize(ctx, tx, a, q.ProjectID, "delivery.artifacts"); err != nil {
			return err
		}
		scope := projects.Scope(q.ProjectID)
		out.CanEdit = s.Demand(ctx, tx, "delivery.migrate", scope) == nil
		out.CanHandover = s.Demand(ctx, tx, "delivery.handover", scope) == nil
		rows, err := tx.QueryContext(ctx, `SELECT m.snapshot FROM delivery_migrations m WHERE space_id=? AND project_id=?
 AND revision=(SELECT MAX(revision) FROM delivery_migrations WHERE space_id=m.space_id AND id=m.id)
 ORDER BY updated_at DESC,rowid DESC LIMIT 21 OFFSET ?`, a.Space, q.ProjectID, q.Offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if len(out.Items) == 20 {
				out.More = true
				break
			}
			var raw []byte
			var item api.JobMigration
			if err = rows.Scan(&raw); err != nil {
				return err
			}
			if json.Unmarshal(raw, &item) != nil || item.ProjectID != q.ProjectID {
				return access.ErrConflict
			}
			out.Items = append(out.Items, item)
		}
		return rows.Err()
	})
	if err != nil {
		return api.MigrationPage{}, err
	}
	return out, nil
}

func (s *Service) MigrationDetail(ctx context.Context, ref api.MigrationRef) (api.JobMigration, error) {
	var out api.JobMigration
	err := s.LocalRead(ctx, "delivery.migration_detail", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.authorize(ctx, tx, a, ref.ProjectID, "delivery.artifacts"); err != nil {
			return err
		}
		var err error
		out, err = loadMigration(ctx, tx, a.Space, ref)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT snapshot FROM delivery_migrations WHERE space_id=? AND project_id=? AND id=? AND revision<=?
 ORDER BY revision DESC LIMIT 100`, a.Space, ref.ProjectID, ref.ID, out.Revision)
		if err != nil {
			return err
		}
		defer rows.Close()
		out.History = []api.MigrationEvent{}
		for rows.Next() {
			var raw []byte
			var item api.JobMigration
			if err = rows.Scan(&raw); err != nil {
				return err
			}
			if json.Unmarshal(raw, &item) != nil || len(item.History) != 1 {
				return access.ErrConflict
			}
			out.History = append(out.History, item.History[0])
		}
		return rows.Err()
	})
	if err != nil {
		return api.JobMigration{}, err
	}
	return out, nil
}
