package host

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"

	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/internal/platform/store"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func Adopt(ctx context.Context, args []string) error {
	if len(args) < 4 {
		return errors.New("usage: adopt-permission SPACE ADMIN POINT VERSION --data DIR --key-file FILE")
	}
	version, err := strconv.ParseInt(args[3], 10, 64)
	if err != nil || version <= 0 {
		return errors.New("positive capability version required")
	}
	c, err := config.Load(args[4:], os.LookupEnv)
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
	s, err := app.New(work.New(db), installed())
	if err != nil {
		return err
	}
	if err := s.AdoptPermission(ctx, args[0], args[1], args[2], version); err != nil {
		return errors.New("could not append delegation limit: check installed permission, version, administrator and existing limits")
	}
	return nil
}
