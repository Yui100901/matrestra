//go:build resources || complete

package host

import (
	"context"
	"github.com/go-chi/chi/v5"

	vaultapp "github.com/Yui100901/matrestra/internal/modules/vault/app"
	vaulthttp "github.com/Yui100901/matrestra/internal/modules/vault/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func mountVault(ctx context.Context, r chi.Router, rt access.Runtime, master []byte) error {
	key, err := rt.Bus.DB.Subkey(ctx, master, vaultapp.KeyPurpose)
	if err != nil {
		return err
	}
	defer clear(key)
	vault, err := vaultapp.New(rt, key)
	if err != nil {
		return err
	}
	vaulthttp.Mount(r, vault)
	return nil
}
