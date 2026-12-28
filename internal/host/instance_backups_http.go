package host

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

func (b *instanceBackups) mount(r chi.Router) {
	r = r.With(backupRequest)
	r.Get(api.Path("instanceBackups"), func(w http.ResponseWriter, r *http.Request) {
		out, err := b.list(r.Context())
		backupReply(w, out, err)
	})
	r.Post(api.Path("instanceBackupReview"), httpx.Post(b.review))
	r.Post(api.Path("instanceBackupCreate"), backupPost(b.create))
	r.Post(api.Path("instanceBackupVerify"), backupPost(b.verify))
	r.Post(api.Path("instanceBackupDownload"), b.download)
}

func backupRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if r.URL.RawQuery != "" {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
		defer cancel()
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(11 * time.Minute))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func backupPost[I any](f func(context.Context, I) (api.InstanceBackup, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in I
		if !httpx.Decode(w, r, &in) {
			return
		}
		out, err := f(r.Context(), in)
		backupReply(w, out, err)
	}
}

func backupReply(w http.ResponseWriter, out any, err error) {
	switch {
	case errors.Is(err, store.ErrMigration):
		httpx.Fail(w, 409, "backup_modules")
	case errors.Is(err, store.ErrSnapshot), errors.Is(err, store.ErrIntegrity), errors.Is(err, store.ErrKey), errors.Is(err, config.ErrKeyFile), errors.Is(err, fs.ErrNotExist):
		httpx.Fail(w, 422, "backup_invalid")
	default:
		httpx.Reply(w, out, err)
	}
}

func (b *instanceBackups) download(w http.ResponseWriter, r *http.Request) {
	var in api.InstanceBackupDownload
	if !httpx.Decode(w, r, &in) {
		return
	}
	ctx := r.Context()
	var archive *store.BackupArchive
	trace, err := b.run(ctx, backupCommand{"download", in.ID}, in.Ticket, func(key []byte, id string) error {
		var err error
		archive, err = b.data.Export(ctx, id, key)
		return err
	})
	if archive != nil {
		defer archive.Close()
	}
	if err != nil {
		backupReply(w, nil, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="matrestra-`+in.ID+`.tar.gz"`)
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Length", strconv.FormatInt(archive.Size, 10))
	if n, err := io.Copy(w, archive); err != nil || n != archive.Size {
		_ = b.failed(ctx, trace, "instance.backup.transfer")
	}
}
