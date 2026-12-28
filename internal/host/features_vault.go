//go:build notifications || ai || delivery || containers || ops || ssh || resources || complete

package host

import (
	"context"
	"github.com/go-chi/chi/v5"

	vaultapp "github.com/Yui100901/matrestra/internal/modules/vault/app"
	vaulthttp "github.com/Yui100901/matrestra/internal/modules/vault/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func mountVault(ctx context.Context, r chi.Router, rt access.Runtime, init startup) error {
	master := init.master
	vault, err := vaultService(ctx, rt, master)
	if err != nil {
		return err
	}
	vault.Consumers, vault.Checks = init.credentialSources, init.credentialChecks
	vaulthttp.Mount(r, vault)
	return nil
}
func vaultService(ctx context.Context, rt access.Runtime, master []byte) (*vaultapp.Service, error) {
	key, err := rt.Bus.DB.Subkey(ctx, master, vaultapp.KeyPurpose)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	return vaultapp.New(rt, key)
}
