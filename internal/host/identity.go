package host

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

func SetupCode(ctx context.Context, c config.Config, out io.Writer) error {
	db, err := Open(ctx, c)
	if err != nil {
		return err
	}
	defer db.Close()
	accounts, err := app.New(work.New(db), installed())
	if err != nil {
		return err
	}
	code, err := accounts.IssueCode(ctx)
	if err != nil {
		return errors.New("setup unavailable, check initialization and recovery state")
	}
	if _, err := fmt.Fprintln(out, code); err != nil {
		return errors.New("could not write setup code")
	}
	return nil
}

func mountIdentity(ctx context.Context, r chi.Router, s *app.Service, m *lifecycle.Manager, checks moduleChecks) {
	r.Group(func(r chi.Router) {
		r.Use(iamhttp.Protect(s))
		iamhttp.Mount(ctx, r, s)
		r.Group(func(r chi.Router) {
			r.Use(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					out := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
					next.ServeHTTP(out, r)
					if out.Status() == http.StatusForbidden {
						s.RecordRejection(r.Context(), "module.access")
					}
				})
			})
			mountModules(r, m, checks)
		})
	})
}
