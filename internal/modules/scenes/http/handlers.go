package sceneshttp

import (
	"net/http"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/scenes/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/go-chi/chi/v5"
)

func Mount(r chi.Router, s *app.Service) {
	r.Post(api.Path("sceneInvoke"), httpx.Post(s.Invoke))
	r.Post(api.Path("sceneGet"), httpx.Post(s.Get))
	r.Post(api.Path("sceneHistory"), httpx.Post(s.History))
	r.Post(api.Path("sceneCatalog"), httpx.Post(s.Catalog))
	r.Post(api.Path("scenePreview"), func(w http.ResponseWriter, r *http.Request) {
		var change api.SceneChange
		if !httpx.Decode(w, r, &change) {
			return
		}
		out, err := s.Preview(r.Context(), change)
		if check := app.PreviewCheck(change, err); check != "" {
			w.Header().Set("X-Matrestra-Scene-Check", check)
		}
		httpx.Reply(w, out, err)
	})
	r.Post(api.Path("sceneReview"), httpx.Post(s.Review))
	r.Post(api.Path("sceneApply"), httpx.Post(s.Apply))
}
