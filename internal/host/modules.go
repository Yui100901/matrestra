package host

import (
	"errors"
	"net/http"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/go-chi/chi/v5"
)

func moduleReply(w http.ResponseWriter, data any, err error) {
	switch {
	case err == nil:
		httpx.JSON(w, 200, data)
	case errors.Is(err, lifecycle.ErrImpact):
		httpx.Fail(w, 500, "configuration_impact_unavailable")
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

// Filled at assembly time and never changed while serving requests. Only
// installed module ids from an authorized list may dispatch a local check.
type moduleChecks map[string]func() []api.ModuleCheck

// Store only the validated counts, never the source environment or targets.
func configured(code string, n int) api.ModuleCheck {
	return api.ModuleCheck{Code: code, Ready: n > 0, Count: &n}
}

func (c moduleChecks) snapshot(id string, items ...api.ModuleCheck) {
	if c != nil {
		c[id] = func() []api.ModuleCheck { return items }
	}
}

func (c moduleChecks) devices(listener, broker bool) {
	for _, id := range []string{"https", "wss"} {
		c[id] = func() []api.ModuleCheck { return []api.ModuleCheck{{Code: "device_listener", Ready: listener}} }
	}
	c["mqtt"] = func() []api.ModuleCheck { return []api.ModuleCheck{{Code: "broker_config", Ready: broker}} }
}

func mountModules(r chi.Router, m *lifecycle.Manager, checks moduleChecks) {
	r.Route("/api/v1/modules", func(r chi.Router) {
		r.Get("/entries", func(w http.ResponseWriter, r *http.Request) {
			data, err := m.Entries(r.Context())
			moduleReply(w, data, err)
		})
		r.Get("/", func(w http.ResponseWriter, r *http.Request) {
			data, err := m.List(r.Context())
			if err == nil {
				for i, item := range data {
					if check := checks[item.ID]; check != nil {
						// A live space check replaces the same startup check.
						// Never append a second, cross-space count to the response.
						for _, value := range check() {
							if !slices.ContainsFunc(data[i].Checks, func(c api.ModuleCheck) bool { return c.Code == value.Code }) {
								data[i].Checks = append(data[i].Checks, value)
							}
						}
					}
				}
			}
			moduleReply(w, data, err)
		})
		r.Post("/{id}/preview", func(w http.ResponseWriter, r *http.Request) {
			var input api.ModulePreview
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
			var input api.ModuleConfirm
			if !httpx.Decode(w, r, &input) {
				return
			}
			state, err := m.Apply(r.Context(), input.Token)
			moduleReply(w, api.ModuleState{State: state}, err)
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
