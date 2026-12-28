package host

import (
	"context"
	"database/sql"

	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/search"
	"github.com/Yui100901/matrestra/internal/platform/store"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type catalogSource = func(context.Context, *sql.Tx, access.Subject, api.Resource) ([]api.CatalogRelation, error)
type credentialSource = func(context.Context, *sql.Tx, access.Subject, api.Credential, bool, *api.VaultUsage) error
type credentialCheck = func(context.Context, api.VaultLocation) (string, error)

// startup is valid only during registration. Services keep derived keys,
// never the installer key, and share one instance with their job handlers.
type startup struct {
	backups           *store.InstanceBackups
	master            []byte
	worker            *work.Worker
	public            chi.Router
	ports             *featurePorts
	checks            moduleChecks
	spaceChecks       lifecycle.SpaceChecks
	spaceHooks        func(module.SpaceHooks)
	search            *search.Registry
	related           map[string]catalogSource
	credentialSources map[string]credentialSource
	credentialChecks  map[string]credentialCheck
}

// All management groups use the same origin, space and session checks.
type featureMount func(context.Context, chi.Router, access.Runtime, startup) error

func mountFeatures(ctx context.Context, r chi.Router, accounts *app.Service, init startup) error {
	init.public = r
	init.spaceHooks = accounts.RegisterSpaceHooks
	init.ports = &featurePorts{}
	rt := access.Runtime{Bus: init.worker.Bus, Authority: accounts}
	init.related = make(map[string]catalogSource)
	init.credentialSources = make(map[string]credentialSource)
	init.credentialChecks = make(map[string]credentialCheck)
	init.search = &search.Registry{Runtime: rt}
	for _, mount := range featureMounts {
		if err := mount(ctx, r.With(iamhttp.Protect(accounts)), rt, init); err != nil {
			return err
		}
	}
	r.With(iamhttp.Protect(accounts)).Post(api.Path("resourceSearch"), httpx.Post(init.search.Search))
	return nil
}
