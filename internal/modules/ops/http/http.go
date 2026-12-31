package opshttp

import (
	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

func Mount(r chi.Router, s *app.Service) {
	r.Get(api.Path("opsList"), httpx.Get(s.List))
	r.Post(api.Path("opsTasks"), httpx.Post(s.Tasks))
	r.Post(api.Path("opsTargetSave"), httpx.Post(s.SaveTarget))
	r.Post(api.Path("opsSettings"), httpx.Post(s.Settings))
	r.Post(api.Path("opsSettingsReview"), httpx.Post(s.SettingsReview))
	r.Post(api.Path("opsSettingsApply"), httpx.Post(s.SettingsApply))
	r.Post(api.Path("opsHost"), httpx.Post(s.Host))
	r.Post(api.Path("opsHostReview"), httpx.Post(s.HostReview))
	r.Post(api.Path("opsHostApply"), httpx.Post(s.HostApply))
	r.Post(api.Path("opsDiagnosticPreview"), httpx.Post(s.DiagnosticPreview))
	r.Post(api.Path("opsDiagnosticApply"), httpx.Post(s.DiagnosticApply))
	r.Post(api.Path("opsDiagnosticRead"), httpx.Post(s.DiagnosticRead))
	r.Post(api.Path("opsDiagnosticCancel"), httpx.Post(s.DiagnosticCancel))
	r.Post(api.Path("opsWeek"), httpx.Post(s.Week))
	r.Post(api.Path("opsSchedulePreview"), httpx.Post(s.SchedulePreview))
	r.Post(api.Path("opsExpand"), httpx.Post(s.Expand))
	r.Post(api.Path("opsPreview"), httpx.Post(s.Preview))
	r.Post(api.Path("opsReview"), httpx.Post(s.Review))
	r.Post(api.Path("opsApply"), httpx.Post(s.Apply))
	r.Post(api.Path("opsDetail"), httpx.Post(s.Detail))
	r.Post(api.Path("opsPlanRuns"), httpx.Post(s.PlanRuns))
	r.Post(api.Path("opsPlanTicks"), httpx.Post(s.PlanTicks))
	r.Post(api.Path("opsVersions"), httpx.Post(s.Versions))
	r.Post(api.Path("opsVersion"), httpx.Post(s.Version))
}
