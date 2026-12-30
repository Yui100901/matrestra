package host

import (
	"context"
	"errors"

	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

func Schemas() ([]store.Schema, error) {
	defs, err := Definitions()
	if err != nil {
		return nil, err
	}
	bundles := map[string]module.Bundle{}
	for _, bundle := range installed() {
		def, err := module.Parse(bundle.Manifest)
		if err != nil {
			return nil, err
		}
		bundles[def.ID] = bundle
	}
	var result []store.Schema
	for _, def := range defs {
		bundle := bundles[def.ID]
		result = append(result, store.Schema{Definition: def, Files: bundle.Migrations, Snapshot: bundle.Snapshot})
	}
	return result, nil
}

func Open(ctx context.Context, c config.Config) (*store.DB, error) {
	schemas, err := Schemas()
	if err != nil {
		return nil, err
	}
	key, err := c.Key()
	if err != nil {
		return nil, err
	}
	db, err := store.Open(ctx, c.Data, key)
	if err != nil {
		for _, safe := range []error{store.ErrKey, store.ErrIntegrity, store.ErrInUse} {
			if errors.Is(err, safe) {
				return nil, safe
			}
		}
		return nil, errors.New("database unavailable")
	}
	if err := db.Migrate(ctx, schemas); err != nil {
		db.Close()
		return nil, errors.New("database migration failed, check package and matching snapshot")
	}
	return db, nil
}
