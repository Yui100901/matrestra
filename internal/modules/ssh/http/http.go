package sshhttp

import (
	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ssh/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

func Mount(r chi.Router, s *app.Service) {
	r.Get(api.Path("sshMonitorPolicy"), httpx.Get(s.MonitorPolicy))
	r.Post(api.Path("sshMonitorPreview"), httpx.Post(s.MonitorPreview))
	r.Post(api.Path("sshMonitorReview"), httpx.Post(s.MonitorReview))
	r.Post(api.Path("sshMonitorApply"), httpx.Post(s.MonitorApply))
	r.Post(api.Path("sshGroupInspection"), httpx.Post(s.GroupInspection))
	r.Post(api.Path("sshHistory"), httpx.Post(s.History))
	r.Post(api.Path("sshMetricInterface"), httpx.Post(s.MetricInterface))
	r.Post(api.Path("sshIncident"), httpx.Post(s.Incident))
	r.Post(api.Path("sshMountUsage"), httpx.Post(s.MountUsage))
	r.Post(api.Path("sshMountAttribution"), httpx.Post(s.MountAttribution))
	r.Post(api.Path("sshMaintenanceImpact"), httpx.Post(s.MaintenanceImpact))
	r.Get(api.Path("sshMaintenanceWindows"), httpx.Get(s.MaintenanceWindows))
	r.Post(api.Path("sshServiceList"), httpx.Post(s.ServiceList))
	r.Post(api.Path("sshServiceReview"), httpx.Post(s.ServiceReview))
	r.Post(api.Path("sshServiceControl"), httpx.Post(s.ServiceControl))
	r.Post(api.Path("sshDetail"), httpx.Post(s.Detail))
	r.Get(api.Path("sshStatuses"), httpx.Get(s.Statuses))
	r.Post(api.Path("sshObserve"), httpx.Post(s.Observe))
	r.Post(api.Path("sshReview"), httpx.Post(s.Review))
	r.Post(api.Path("sshApply"), httpx.Post(s.Apply))
	r.Post(api.Path("sshProbe"), httpx.Post(s.Probe))
	r.Post(api.Path("sshMetrics"), httpx.Post(s.Metrics))
	r.Post(api.Path("sshInspection"), httpx.Post(s.Inspection))
	r.Post(api.Path("sshMetricsSettings"), httpx.Post(s.MetricsSettings))
	r.Post(api.Path("sshCollect"), httpx.Post(s.Collect))
}
