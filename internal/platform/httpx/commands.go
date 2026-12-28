package httpx

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/remote/preflight"
	"github.com/Yui100901/matrestra/internal/platform/store"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func Reply(w http.ResponseWriter, result any, err error) {
	switch {
	case err == nil:
		JSON(w, http.StatusOK, result)
	case errors.Is(err, access.ErrInvalid):
		Fail(w, 400, "invalid_input")
	case errors.Is(err, access.ErrSession):
		Fail(w, 401, "authentication_required")
	case errors.Is(err, access.ErrDenied):
		Fail(w, 403, "permission_denied")
	case errors.Is(err, access.ErrClosed):
		Fail(w, 404, "setup_unavailable")
	case errors.Is(err, access.ErrConflict):
		Fail(w, 409, "conflict")
	case errors.Is(err, work.ErrSpaceStopped):
		Fail(w, 409, "space_stopped")
	case errors.Is(err, access.ErrLastAdmin):
		Fail(w, 409, "last_administrator")
	case errors.Is(err, access.ErrLimit):
		Fail(w, 429, "retry_later")
	case store.IsBusy(err):
		log.Printf("request=%q status=503 reason=storage_busy", w.Header().Get(RequestID))
		Fail(w, http.StatusServiceUnavailable, "storage_busy")
	case preflight.Code(err) != "":
		Fail(w, http.StatusUnprocessableEntity, preflight.Code(err))
	default:
		Fail(w, 500, "internal_error")
	}
}

func Get[T any](fn func(context.Context) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { out, err := fn(r.Context()); Reply(w, out, err) }
}

func Post[I, O any](fn func(context.Context, I) (O, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in I
		if !Decode(w, r, &in) {
			return
		}
		out, err := fn(r.Context(), in)
		Reply(w, out, err)
	}
}

func Change[I any](fn func(context.Context, I) error) http.HandlerFunc {
	return Post(func(ctx context.Context, in I) (api.Done, error) {
		err := fn(ctx, in)
		return api.Done{OK: err == nil}, err
	})
}
