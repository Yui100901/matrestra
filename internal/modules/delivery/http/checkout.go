package deliveryhttp

import (
	"context"
	"errors"
	"net/http"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

// Only interactive checkouts report the failing stage. Public push responses keep
// their existing generic rejection, with no information about the repository.
func checkout[I, O any](fn func(context.Context, I) (O, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in I
		if !httpx.Decode(w, r, &in) {
			return
		}
		out, err := fn(r.Context(), in)
		var code string
		switch {
		case errors.Is(err, gitstore.ErrGitClient):
			code = "source_git_client"
		case errors.Is(err, gitstore.ErrSSHIdentity):
			code = "source_host_key"
		case errors.Is(err, gitstore.ErrSSHAuth):
			code = "source_auth"
		case errors.Is(err, gitstore.ErrSource):
			code = "source_fetch"
		case errors.Is(err, gitstore.ErrTree):
			code = "source_tree"
		case errors.Is(err, gitstore.ErrObject):
			code = "source_object"
		case errors.Is(err, gitstore.ErrScratch):
			code = "source_scratch"
		case errors.Is(err, gitstore.ErrArchive):
			code = "source_store"
		default:
			httpx.Reply(w, out, err)
			return
		}
		httpx.JSON(w, http.StatusUnprocessableEntity, api.Problem{Code: code, RequestID: w.Header().Get(httpx.RequestID)})
	}
}
