//go:build resources

package host

import (
	"context"

	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	vaultapp "github.com/Yui100901/matrestra/internal/modules/vault/app"
	vaulthttp "github.com/Yui100901/matrestra/internal/modules/vault/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func mountFeatures(ctx context.Context, r chi.Router, accounts *app.Service, bus *work.Bus, c config.Config) error {
	master, err := c.Key()
	if err != nil {
		return err
	}
	defer clear(master)
	key, err := bus.DB.Subkey(ctx, master, vaultapp.KeyPurpose)
	if err != nil {
		return err
	}
	defer clear(key)
	runtime := access.Runtime{Bus: bus, Authority: accounts}
	vault, err := vaultapp.New(runtime, key)
	if err != nil {
		return err
	}
	r.Group(func(r chi.Router) {
		r.Use(iamhttp.Protect(accounts))
		vaulthttp.Mount(r, vault)
	})
	return nil
}
