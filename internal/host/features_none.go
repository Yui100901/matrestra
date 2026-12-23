//go:build !resources

package host

import (
	"context"

	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/go-chi/chi/v5"
)

func mountFeatures(context.Context, chi.Router, *app.Service, *work.Bus, config.Config) error {
	return nil
}
