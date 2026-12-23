package host

import (
	"context"

	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// The generated assembly names the adapters that exist in this executable.
type featureWorker func(*work.Worker, access.Runtime)

func registerWorkers(w *work.Worker, accounts *app.Service) {
	rt := access.Runtime{Bus: w.Bus, Authority: accounts}
	for _, register := range featureWorkers {
		register(w, rt)
	}
}

// All management groups use the same origin, space and session checks.
type featureMount func(context.Context, chi.Router, access.Runtime, []byte) error

func mountFeatures(ctx context.Context, r chi.Router, accounts *app.Service, bus *work.Bus, master []byte) error {
	rt := access.Runtime{Bus: bus, Authority: accounts}
	for _, mount := range featureMounts {
		if err := mount(ctx, r.With(iamhttp.Protect(accounts)), rt, master); err != nil {
			return err
		}
	}
	return nil
}
