package deliveryhttp

import (
	"context"
	"errors"
	"net/http"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

// Only interactive checkouts report measurements. Public push responses keep
// their existing generic rejection, with no information about the repository.
func checkout[I, O any](fn func(context.Context, I) (O, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in I
		if !httpx.Decode(w, r, &in) {
			return
		}
		out, err := fn(r.Context(), in)
		var limit *gitstore.CapacityError
		if !errors.As(err, &limit) {
			httpx.Reply(w, out, err)
			return
		}
		httpx.JSON(w, http.StatusUnprocessableEntity, struct {
			api.Problem
			Capacity api.DeliveryCheck `json:"capacity"`
		}{api.Problem{Code: limit.Check.Code, RequestID: w.Header().Get(httpx.RequestID)}, limit.Check})
	}
}
