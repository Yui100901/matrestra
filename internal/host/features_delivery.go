//go:build delivery || complete

package host

import (
	"context"
	"github.com/go-chi/chi/v5"
	"os"

	delivery "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	deliveryhttp "github.com/Yui100901/matrestra/internal/modules/delivery/http"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func mountDelivery(ctx context.Context, r chi.Router, rt access.Runtime, init startup) error {
	sources, err := gitstore.Parse(os.Getenv("MATRESTRA_GIT_SOURCES"))
	if err != nil {
		return err
	}
	vault, err := vaultService(ctx, rt, init.master)
	if err != nil {
		return err
	}
	s := &delivery.Service{Runtime: rt, Vault: vault, Origins: sources, Project: projects.Workspace}
	deliveryhttp.Mount(r, s)
	return nil
}
