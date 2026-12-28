package deliveryhttp

import (
	"io"
	"mime"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

func Hooks(r chi.Router, s *app.Service) {
	mountExternalReports(r, s)
	r.Post("/hooks/gitea/{id}", func(w http.ResponseWriter, r *http.Request) {
		reject := func(code int) {
			httpx.JSON(w, code, api.HookReply{Tracking: w.Header().Get(httpx.RequestID), Decision: "payload"})
		}
		mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mt != "application/json" || r.Header.Get("Content-Encoding") != "" {
			reject(415)
			return
		}
		for _, k := range []string{"X-Gitea-Delivery", "X-Gitea-Event", "X-Gitea-Signature"} {
			if len(r.Header.Values(k)) != 1 {
				reject(400)
				return
			}
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			reject(413)
			return
		}
		out := s.Receive(r.Context(), app.Push{ID: chi.URLParam(r, "id"), Delivery: r.Header.Get("X-Gitea-Delivery"), Signature: r.Header.Get("X-Gitea-Signature"), Event: r.Header.Get("X-Gitea-Event"), Body: data})
		code := 503
		switch out.Decision {
		case "accepted":
			code = 202
		case "ignored", "duplicate":
			code = 200
		case "event", "payload":
			code = 400
		case "signature", "repository":
			code = 403
		case "conflict", "inactive", "paused":
			code = 409
		}
		httpx.JSON(w, code, out)
	})
}
