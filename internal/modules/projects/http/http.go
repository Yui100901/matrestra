package projectshttp

import (
	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/projects/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

func Mount(r chi.Router, s *app.Service) {
	r.Post(api.Path("projectSearch"), httpx.Post(s.Search))
	r.Post(api.Path("projectDetail"), httpx.Post(s.Detail))
	r.Post(api.Path("serverProjects"), httpx.Post(s.ServerProjects))
	r.Post(api.Path("variableSets"), httpx.Post(s.VariableSets))
	r.Post(api.Path("variableSetChange"), httpx.Post(s.ChangeVariableSet))
	r.Post(api.Path("projectSettings"), httpx.Post(s.Settings))
	r.Post(api.Path("variablePreview"), httpx.Post(s.PreviewVariables))
	r.Post(api.Path("variableReview"), httpx.Post(s.ReviewVariables))
	r.Post(api.Path("variableApply"), httpx.Post(s.ApplyVariables))
	r.Post(api.Path("settingPins"), httpx.Post(s.SettingPins))
	r.Post(api.Path("settingHistory"), httpx.Post(s.SettingHistory))
	r.Post(api.Path("settingPreview"), httpx.Post(s.PreviewSetting))
	r.Post(api.Path("settingReview"), httpx.Post(s.ReviewSetting))
	r.Post(api.Path("settingApply"), httpx.Post(s.ApplySetting))
	r.Post(api.Path("projectPreview"), httpx.Post(s.Preview))
	r.Post(api.Path("projectReview"), httpx.Post(s.Review))
	r.Post(api.Path("projectApply"), httpx.Post(s.Apply))
	r.Post(api.Path("projectCheck"), httpx.Change(s.CheckUse))
}
