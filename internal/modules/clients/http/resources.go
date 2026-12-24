package clientshttp

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/clients/app"
	"github.com/Yui100901/matrestra/internal/modules/clients/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/fields"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/Yui100901/matrestra/protocol/control"
	"github.com/go-chi/chi/v5"
)

func failure(w http.ResponseWriter, err error) {
	status, code := 500, "internal_error"
	switch {
	case errors.Is(err, access.ErrSession):
		status, code = 401, "invalid_token"
		w.Header().Set("WWW-Authenticate", `Bearer realm="control"`)
	case errors.Is(err, access.ErrDenied):
		status, code = 403, "permission_denied"
	case errors.Is(err, access.ErrInvalid):
		status, code = 400, "invalid_request"
	case errors.Is(err, access.ErrConflict):
		status, code = 409, "conflict"
	case errors.Is(err, access.ErrLimit):
		status, code = 429, "rate_limited"
		w.Header().Set("Retry-After", "60")
	case errors.Is(err, app.ErrResync):
		status, code = 410, "resync_required"
	case errors.Is(err, app.ErrQuota):
		status, code = 429, "quota_exhausted"
	}
	httpx.Fail(w, status, code)
}

type authenticated func(http.ResponseWriter, *http.Request, string) error

// No query-string credentials, session fallback or alternate authentication
// channel. A proxy must also preserve the single Authorization header.
func resource(fn authenticated) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.RawPath != "" || r.Method == http.MethodGet && r.ContentLength != 0 {
			failure(w, access.ErrInvalid)
			return
		}
		scheme, bearer, ok := strings.Cut(r.Header.Get("Authorization"), " ")
		if len(r.Header.Values("Authorization")) != 1 || !ok || !strings.EqualFold(scheme, "Bearer") || !domain.Identifier(bearer) {
			failure(w, access.ErrSession)
			return
		}
		if err := fn(w, r, bearer); err != nil {
			failure(w, err)
		}
	}
}

func resources(r chi.Router, s *app.Service) {
	r.Get("/instances/{id}/properties", resource(func(w http.ResponseWriter, r *http.Request, token string) error {
		out, err := s.Properties(r.Context(), token, chi.URLParam(r, "id"))
		if err != nil {
			return err
		}
		httpx.JSON(w, 200, out)
		return nil
	}))
	r.Get("/instances/{id}/operations", resource(func(w http.ResponseWriter, r *http.Request, token string) error {
		out, err := s.Catalog(r.Context(), token, chi.URLParam(r, "id"))
		if err != nil {
			return err
		}
		httpx.JSON(w, 200, out)
		return nil
	}))
	r.Post("/instances/{id}/operations/{key}/versions/{version}/invocations", resource(submit(s)))
	r.Get("/invocations/{id}", resource(func(w http.ResponseWriter, r *http.Request, token string) error {
		id := chi.URLParam(r, "id")
		if !domain.Identifier(id) {
			return access.ErrDenied
		}
		out, err := s.Result(r.Context(), token, id)
		if err != nil {
			return err
		}
		httpx.JSON(w, 200, out)
		return nil
	}))
}

func submit(s *app.Service) authenticated {
	// SQLite has one writer. A burst of identical retries must not spend its
	// transaction budget waiting for earlier submissions. Bound the queue,
	// admit one writer at a time, and still authorize each request afresh.
	queue := make(chan struct{}, 32)
	writer := make(chan struct{}, 1)
	return func(w http.ResponseWriter, r *http.Request, token string) error {
		if len(r.Header.Values("Idempotency-Key")) != 1 || r.Header.Get("Idempotency-Key") == "" || len(r.Header.Values("Content-Encoding")) != 0 {
			return access.ErrInvalid
		}
		raw := chi.URLParam(r, "version")
		version, err := strconv.ParseInt(raw, 10, 64)
		ref := api.OperationRef{InstanceID: chi.URLParam(r, "id"), Key: chi.URLParam(r, "key"), Version: version}
		if err != nil || version < 1 || strconv.FormatInt(version, 10) != raw || !fields.Key(ref.Key) {
			return access.ErrInvalid
		}
		media, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if len(r.Header.Values("Content-Type")) != 1 || err != nil || media != "application/json" || len(params) > 0 && (len(params) != 1 || !strings.EqualFold(params["charset"], "utf-8")) {
			return access.ErrInvalid
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16384))
		if err != nil {
			return access.ErrInvalid
		}
		select {
		case queue <- struct{}{}:
		default:
			return access.ErrLimit
		}
		defer func() { <-queue }()
		select {
		case writer <- struct{}{}:
		case <-r.Context().Done():
			return r.Context().Err()
		case <-time.After(8 * time.Second):
			return access.ErrLimit
		}
		out, err := func() (control.Accepted, error) {
			defer func() { <-writer }()
			return s.Submit(r.Context(), token, ref, r.Header.Get("Idempotency-Key"), body)
		}()
		if err != nil {
			return err
		}
		w.Header().Set("Location", out.StatusURL)
		httpx.JSON(w, http.StatusAccepted, out)
		return nil
	}
}
