package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Stored adapts a provider-owned, transaction-local projection.
func Stored(rt access.Runtime, module string,
	resource func(context.Context, *sql.Tx, string, api.LogSource) (access.ObjectCheck, error),
	read func(context.Context, *sql.Tx, string, string, contract.Cursor) (contract.Batch, error)) Adapter {
	return Adapter{Module: module, local: read,
		Resources: func(ctx context.Context, tx *sql.Tx, space string, v api.LogSource) ([]access.ObjectCheck, error) {
			check, err := resource(ctx, tx, space, v)
			return []access.ObjectCheck{check}, err
		},
		Freeze: func(ctx context.Context, tx *sql.Tx, a access.Subject, v api.LogSource) (string, error) {
			check, err := resource(ctx, tx, a.Space, v)
			if err != nil {
				return "", err
			}
			return module + ".v1", rt.Background(ctx, tx, a, check.Point, check.Target)
		},
		Read: func(ctx context.Context, c Collection, cur contract.Cursor, guard func(context.Context, *sql.Tx) error) (contract.Batch, error) {
			var b contract.Batch
			err := rt.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
				if err := guard(ctx, tx); err != nil {
					return err
				}
				var err error
				b, err = read(ctx, tx, c.Actor.Space, c.Source.Target, cur)
				return err
			})
			return b, err
		}}
}
