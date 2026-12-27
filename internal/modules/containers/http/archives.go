package containershttp

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/go-chi/chi/v5"
)

func mountArchives(r chi.Router, s *app.Service) {
	r.Post(api.Path("imageArchiveUpload"), func(w http.ResponseWriter, r *http.Request) {
		var ref api.ContainerTarget
		if r.Header.Get("Content-Type") != "application/x-tar" || len(r.Header.Values("X-Matrestra-Target")) != 1 || json.Unmarshal([]byte(r.Header.Get("X-Matrestra-Target")), &ref) != nil || ref.Revision <= 0 {
			httpx.Fail(w, 400, "invalid_request")
			return
		}
		// Only archive transfers may outlast the standard short JSON deadlines.
		controller := http.NewResponseController(w)
		until := time.Now().Add(30 * time.Minute)
		_ = controller.SetReadDeadline(until)
		_ = controller.SetWriteDeadline(until)
		result, err := s.UploadArchive(r.Context(), ref, r.Body)
		httpx.Reply(w, result, err)
	})
	r.Post(api.Path("imageArchiveDownload"), func(w http.ResponseWriter, r *http.Request) {
		var ref api.ContainerRef
		if !httpx.Decode(w, r, &ref) {
			return
		}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(30 * time.Minute))
		started := false
		err := s.DownloadArchive(r.Context(), ref, func(n int64) io.Writer {
			w.Header().Set("Content-Type", "application/x-tar")
			w.Header().Set("Content-Disposition", "attachment; filename=image.tar")
			w.Header().Set("Content-Length", strconv.FormatInt(n, 10))
			w.Header().Set("Cache-Control", "no-store")
			started = true
			return w
		})
		if err != nil {
			if started {
				panic(http.ErrAbortHandler)
			}
			httpx.Reply(w, nil, err)
		}
	})
}
