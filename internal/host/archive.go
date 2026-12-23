package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"os"
	"path/filepath"

	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/store"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func ArchiveModule(ctx context.Context, args []string) error {
	if len(args) < 1 {
		return errors.New("usage: archive-module MODULE --data DIR --key-file FILE")
	}
	var bundle module.Bundle
	for _, b := range installed() {
		d, err := module.Parse(b.Manifest)
		if err != nil {
			return err
		}
		if b.Retainable && d.ID == args[0] {
			bundle = b
			break
		}
	}
	if !bundle.Retainable {
		return errors.New("module does not support offline retention in this package")
	}
	c, err := config.Load(args[1:], os.LookupEnv)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(c.Data, store.DatabaseFile)); err != nil {
		return errors.New("database missing")
	}
	db, err := Open(ctx, c)
	if err != nil {
		return err
	}
	defer db.Close()
	if frozen, err := db.Frozen(ctx); err != nil || frozen {
		return errors.New("database isolated: reconciliation required")
	}
	bus := work.New(db)
	if err := db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if err := db.ArchiveSchema(ctx, tx, bundle); err != nil {
			return err
		}
		return bus.Audit(ctx, tx, work.Trace{Space: "platform", Actor: "offline", Subject: "operator", Target: args[0], Cause: rand.Text()}, "module.archive", "ok")
	}); err != nil {
		return errors.New("could not archive module: disable it and resolve outstanding work first")
	}
	return nil
}
