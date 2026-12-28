package actionshttp

import (
	"context"
	"errors"
	"net/http"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/go-chi/chi/v5"
)

func Mount(r chi.Router, s *app.Service) {
	r.Get(api.Path("actionGateways"), httpx.Get(s.Gateways))
	r.Post(api.Path("actionGatewayCheck"), httpx.Post(s.GatewayCheck))
	r.Post(api.Path("actionGatewayApply"), httpx.Post(s.GatewayApply))
	r.Get(api.Path("actionNodes"), httpx.Get(s.Nodes))
	r.Post(api.Path("actionPreview"), manual(s.Preview))
	r.Post(api.Path("actionReview"), manual(s.Review))
	r.Post(api.Path("actionApply"), manual(s.Apply))
	r.Post(api.Path("actionGet"), httpx.Post(s.Get))
	r.Post(api.Path("actionTasks"), httpx.Post(s.Tasks))
	r.Post(api.Path("actionReceipts"), httpx.Post(s.Receipts))
	r.Post(api.Path("actionList"), httpx.Post(s.List))
	r.Post(api.Path("actionReviewCheck"), httpx.Post(s.ReviewCheck))
	r.Post(api.Path("actionCheck"), httpx.Post(s.CheckResult))
}

// Keep the problem non-identifying. Authorized history supplies the evidence.
func manual[I, O any](fn func(context.Context, I) (O, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in I
		if !httpx.Decode(w, r, &in) {
			return
		}
		out, err := fn(r.Context(), in)
		if errors.Is(err, app.ErrReconcile) {
			httpx.Fail(w, http.StatusConflict, "action_pending_check")
			return
		}
		httpx.Reply(w, out, err)
	}
}
