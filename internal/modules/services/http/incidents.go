package serviceshttp

import (
	"context"

	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

type incidentCases interface {
	Detail(context.Context, api.ServiceIncidentRef) (api.ServiceIncidentCase, error)
	Apply(context.Context, api.ServiceIncidentApply) (api.ServiceIncidentCase, error)
	Changes(context.Context, api.ServiceIncidentQuery) (api.ServiceIncidentChanges, error)
}

func MountIncidents(r chi.Router, cases incidentCases) {
	r.Post(api.Path("serviceIncident"), httpx.Post(cases.Detail))
	r.Post(api.Path("serviceIncidentApply"), httpx.Post(cases.Apply))
	r.Post(api.Path("serviceIncidentChanges"), httpx.Post(cases.Changes))
}
