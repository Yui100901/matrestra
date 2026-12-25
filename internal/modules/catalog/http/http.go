package cataloghttp

import (
	"github.com/Yui100901/matrestra/api"
	catalogapp "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/go-chi/chi/v5"
)

func Mount(r chi.Router, s *catalogapp.Service) {
	r.Post(api.Path("catalogSearch"), httpx.Post(s.Search))
	r.Post(api.Path("catalogSuggest"), httpx.Post(s.Suggest))
	r.Post(api.Path("catalogExport"), httpx.Post(s.Export))
	r.Post(api.Path("catalogDefine"), httpx.Post(s.Define))
	r.Post(api.Path("catalogPreview"), httpx.Post(s.Preview))
	r.Post(api.Path("catalogReview"), httpx.Post(s.Review))
	r.Post(api.Path("catalogApply"), httpx.Post(s.Apply))
	r.Get(api.Path("catalogViews"), httpx.Get(s.Views))
	r.Post(api.Path("resourceDocuments"), httpx.Post(s.Documents))
	r.Post(api.Path("resourceSaveDocument"), httpx.Post(s.SaveDocument))
	r.Post(api.Path("resourceArchiveDocument"), httpx.Change(s.ArchiveDocument))
	r.Post(api.Path("resourceFile"), httpx.Post(s.Download))
	r.Post(api.Path("resourcePin"), httpx.Change(s.Pin))
	r.Post(api.Path("resourceRepin"), httpx.Change(s.Repin))
	r.Post(api.Path("resourceUnpin"), httpx.Change(s.Unpin))
	r.Post(api.Path("catalogSaveView"), httpx.Post(s.SaveView))
	r.Post(api.Path("catalogRemoveView"), httpx.Change(s.RemoveView))
}
