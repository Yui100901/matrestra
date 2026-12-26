package host

import (
	"context"

	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/Yui100901/matrestra/internal/platform/search"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// startup is valid only during registration. Services keep derived keys,
// never the installer key, and share one instance with their job handlers.
type startup struct {
	master []byte
	worker *work.Worker
	public chi.Router
	ports  *featurePorts
	checks moduleChecks
	search *search.Registry
}

// All management groups use the same origin, space and session checks.
type featureMount func(context.Context, chi.Router, access.Runtime, startup) error

func mountFeatures(ctx context.Context, r chi.Router, accounts *app.Service, init startup) error {
	init.public = r
	init.ports = &featurePorts{}
	rt := access.Runtime{Bus: init.worker.Bus, Authority: accounts}
	init.search = &search.Registry{Runtime: rt}
	for _, mount := range featureMounts {
		if err := mount(ctx, r.With(iamhttp.Protect(accounts)), rt, init); err != nil {
			return err
		}
	}
	r.With(iamhttp.Protect(accounts)).Post(api.Path("resourceSearch"), httpx.Post(init.search.Search))
	return nil
}
