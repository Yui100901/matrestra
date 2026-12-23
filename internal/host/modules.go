package host

import (
	"errors"
	"net/http"

	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/go-chi/chi/v5"
)

func moduleReply(w http.ResponseWriter, data any, err error) {
	switch {
	case err == nil:
		httpx.JSON(w, 200, data)
	case errors.Is(err, lifecycle.ErrDenied):
		httpx.Fail(w, 403, "permission_denied")
	case errors.Is(err, lifecycle.ErrNotInstalled), errors.Is(err, work.ErrUnavailable):
		httpx.Fail(w, 404, "module_unavailable")
	case errors.Is(err, lifecycle.ErrBlocked), errors.Is(err, lifecycle.ErrConflict):
		httpx.Fail(w, 409, "refresh_impact")
	default:
		httpx.Fail(w, 500, "internal_error")
	}
}

func mountModules(r chi.Router, m *lifecycle.Manager) {
	r.Route("/api/v1/modules", func(r chi.Router) {
		r.Get("/entries", func(w http.ResponseWriter, r *http.Request) {
			data, err := m.Entries(r.Context())
			moduleReply(w, data, err)
		})
		r.Get("/", func(w http.ResponseWriter, r *http.Request) {
			data, err := m.List(r.Context())
			moduleReply(w, data, err)
		})
		r.Post("/{id}/preview", func(w http.ResponseWriter, r *http.Request) {
			var input struct {
				Enable *bool `json:"enable"`
			}
			if !httpx.Decode(w, r, &input) {
				return
			}
			if input.Enable == nil {
				httpx.Fail(w, 400, "missing_enable")
				return
			}
			data, err := m.Preview(r.Context(), chi.URLParam(r, "id"), *input.Enable)
			moduleReply(w, data, err)
		})
		r.Post("/apply", func(w http.ResponseWriter, r *http.Request) {
			var input struct {
				Token string `json:"token"`
			}
			if !httpx.Decode(w, r, &input) {
				return
			}
			state, err := m.Apply(r.Context(), input.Token)
			moduleReply(w, map[string]string{"state": state}, err)
		})
		r.Get("/{id}/page", func(w http.ResponseWriter, r *http.Request) {
			data, err := m.Page(r.Context(), chi.URLParam(r, "id"))
			moduleReply(w, data, err)
		})
		r.Post("/{id}/operations", func(w http.ResponseWriter, r *http.Request) {
			op, err := m.Start(r.Context(), chi.URLParam(r, "id"))
			moduleReply(w, map[string]string{"id": op}, err)
		})
		r.Post("/{id}/receipts", func(w http.ResponseWriter, r *http.Request) {
			var input struct {
				ID string `json:"id"`
			}
			if !httpx.Decode(w, r, &input) {
				return
			}
			err := m.Receipt(r.Context(), chi.URLParam(r, "id"), input.ID)
			moduleReply(w, map[string]bool{"received": true}, err)
		})
	})
}
