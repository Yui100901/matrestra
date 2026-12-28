package deliveryhttp

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/go-chi/chi/v5"
)

func mountExternalJobs(r chi.Router, s *app.Service) {
	r.Post(api.Path("externalJobs"), httpx.Post(s.ExternalJobs))
	r.Post(api.Path("externalJobPreview"), httpx.Post(s.ExternalJobPreview))
	r.Post(api.Path("externalJobHistory"), httpx.Post(s.ExternalJobHistory))
	r.Post(api.Path("externalJobSubscribe"), httpx.Post(s.ExternalJobSubscribe))
	r.Post(api.Path("externalJobReview"), httpx.Post(s.ExternalJobReview))
	r.Post(api.Path("externalJobApply"), httpx.Post(s.ExternalJobApply))
}

func externalFailure(w http.ResponseWriter, err error) {
	if errors.Is(err, access.ErrSession) {
		httpx.Fail(w, http.StatusUnauthorized, "invalid_job_token")
		return
	}
	httpx.Reply(w, nil, err)
}

// The public receiver accepts no session credentials as authorization and
// never reflects a submitted identifier, token, payload or error string.
func mountExternalReports(r chi.Router, s *app.Service) {
	r.Post("/hooks/external-jobs/{id}/report", func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		const header = "X-Matrestra-Job-Token"
		if r.URL.RawQuery != "" || len(r.Header.Values(header)) != 1 {
			externalFailure(w, access.ErrSession)
			return
		}
		token := r.Header.Get(header)
		if err := s.CheckExternalToken(r.Context(), id, token); err != nil {
			externalFailure(w, err)
			return
		}
		mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mt != "application/json" || len(r.Header.Values("Content-Type")) != 1 || len(r.Header.Values("Content-Encoding")) != 0 {
			httpx.Fail(w, http.StatusUnsupportedMediaType, "json_required")
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8192))
		if err != nil {
			httpx.Fail(w, http.StatusRequestEntityTooLarge, "invalid_request")
			return
		}
		var in app.ExternalReport
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.DisallowUnknownFields()
		if !utf8.Valid(body) || dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request")
			return
		}
		out, err := s.ReceiveExternal(r.Context(), id, token, in)
		if err != nil {
			externalFailure(w, err)
			return
		}
		httpx.JSON(w, http.StatusCreated, out)
	})
}
