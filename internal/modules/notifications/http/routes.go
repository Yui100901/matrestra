package notificationshttp

import (
	"net/http"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/notifications/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/go-chi/chi/v5"
)

func Mount(r chi.Router, s *app.Service) {
	// Hide dormant routes. Each operation also checks the live permission
	// and lifecycle state inside its own transaction.
	r = r.With(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			tx, err := s.Bus.DB.Read().BeginTx(req.Context(), nil)
			if err != nil {
				httpx.Fail(w, 503, "unavailable")
				return
			}
			err = s.Bus.Require(req.Context(), tx, "notifications")
			_ = tx.Rollback()
			if err != nil {
				httpx.Fail(w, 404, "not_found")
				return
			}
			next.ServeHTTP(w, req)
		})
	})
	r.Get(api.Path("smtpSettings"), httpx.Get(s.Settings))
	r.Post(api.Path("smtpPreview"), httpx.Post(s.Preview))
	r.Post(api.Path("smtpReview"), httpx.Post(s.Review))
	r.Put(api.Path("smtpApply"), httpx.Post(s.Apply))
	r.Post(api.Path("smtpTest"), httpx.Post(s.Test))
	r.Get(api.Path("emailProfile"), httpx.Get(s.Profile))
	r.Put(api.Path("emailPreferences"), httpx.Post(s.Preferences))
	r.Post(api.Path("emailReview"), httpx.Post(s.ReviewEmail))
	r.Post(api.Path("emailRequest"), httpx.Post(s.RequestEmail))
	r.Post(api.Path("emailVerify"), httpx.Post(s.VerifyEmail))
	r.Post(api.Path("mailHistory"), httpx.Post(s.History))
	r.Post(api.Path("mailReview"), httpx.Post(s.ReviewDecision))
	r.Post(api.Path("mailApply"), httpx.Post(s.ApplyDecision))
	r.Post(api.Path("notificationInbox"), httpx.Post(s.Inbox))
	r.Post(api.Path("notificationRead"), httpx.Post(s.ReadNotifications))
	r.Put(api.Path("notificationSubscription"), httpx.Post(s.Subscribe))
}
