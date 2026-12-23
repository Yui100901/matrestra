// Package iamhttp adapts identity operations to first-party, same-origin HTTP.
package iamhttp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
)

const CookieName = "matrestra_session"

func local(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	return net.ParseIP(host).IsLoopback() || strings.EqualFold(host, "localhost")
}

func cookie(w http.ResponseWriter, r *http.Request, value string) {
	c := http.Cookie{Name: CookieName, Value: value, Path: "/api/v1", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil || !local(r.Host)}
	if value == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, &c)
}

// Protect applies to both the account endpoints and the module lifecycle
// endpoints. Only a loopback peer may terminate TLS on the host's behalf.
func Protect(s *app.Service) func(http.Handler) http.Handler {
	csrf := http.NewCrossOriginProtection()
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.TLS == nil && !local(r.RemoteAddr) {
				httpx.Fail(w, 403, "secure_transport_required")
				return
			}
			if csrf.Check(r) != nil {
				s.RecordRejection(r.Context(), "request.origin")
				httpx.Fail(w, 403, "permission_denied")
				return
			}
			ctx := app.WithExpectedSpace(r.Context(), r.Header.Get("X-Matrestra-Space"))
			if c, err := r.Cookie(CookieName); err == nil {
				ctx = app.WithSession(ctx, c.Value)
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func reply(w http.ResponseWriter, result any, err error) {
	switch {
	case err == nil:
		httpx.JSON(w, http.StatusOK, result)
	case errors.Is(err, app.ErrInvalid):
		httpx.Fail(w, 400, "invalid_input")
	case errors.Is(err, app.ErrSession):
		httpx.Fail(w, 401, "authentication_required")
	case errors.Is(err, app.ErrDenied):
		httpx.Fail(w, 403, "permission_denied")
	case errors.Is(err, app.ErrClosed):
		httpx.Fail(w, 404, "setup_unavailable")
	case errors.Is(err, app.ErrConflict):
		httpx.Fail(w, 409, "conflict")
	case errors.Is(err, app.ErrLastAdmin):
		httpx.Fail(w, 409, "last_administrator")
	case errors.Is(err, app.ErrLimit):
		httpx.Fail(w, 429, "retry_later")
	default:
		httpx.Fail(w, 500, "internal_error")
	}
}

func get[T any](fn func(context.Context) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { out, err := fn(r.Context()); reply(w, out, err) }
}

func post[I, O any](fn func(context.Context, I) (O, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in I
		if !httpx.Decode(w, r, &in) {
			return
		}
		out, err := fn(r.Context(), in)
		reply(w, out, err)
	}
}

func change[I any](fn func(context.Context, I) error) http.HandlerFunc {
	return post(func(ctx context.Context, in I) (api.Done, error) {
		err := fn(ctx, in)
		return api.Done{OK: err == nil}, err
	})
}

func issue[I any](fn func(context.Context, I) (string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in I
		if !httpx.Decode(w, r, &in) {
			return
		}
		token, err := fn(r.Context(), in)
		if err == nil {
			cookie(w, r, token)
		}
		reply(w, api.Done{OK: err == nil}, err)
	}
}

func Mount(ctx context.Context, r chi.Router, s *app.Service) {
	paths := map[string]string{}
	for _, e := range api.Endpoints {
		paths[e.Name] = e.Path
	}
	r.Get(paths["setup"], get(s.Setup))
	r.Post(paths["bootstrap"], change(s.Bootstrap))
	r.Post(paths["login"], issue(s.Login))
	r.Get(paths["me"], get(s.Me))
	r.Post(paths["logout"], func(w http.ResponseWriter, r *http.Request) {
		err := s.Logout(r.Context())
		if err == nil {
			cookie(w, r, "")
		}
		reply(w, api.Done{OK: err == nil}, err)
	})
	r.Post(paths["password"], func(w http.ResponseWriter, r *http.Request) {
		var in api.PasswordChange
		if !httpx.Decode(w, r, &in) {
			return
		}
		err := s.ChangePassword(r.Context(), in)
		if err == nil {
			cookie(w, r, "")
		}
		reply(w, api.Done{OK: err == nil}, err)
	})
	r.Post(paths["switchSpace"], issue(s.Switch))
	r.Get(paths["sessions"], get(s.Sessions))
	r.Post(paths["revoke"], change(s.Revoke))
	r.Post(paths["createSpace"], post(s.CreateSpace))
	r.Get(paths["audit"], get(s.Audit))
	if s.HasObjects() {
		r.Post(paths["objects"], post(s.Objects))
		r.Post(paths["objectCount"], post(s.ObjectCount))
		r.Post(paths["exportObjects"], post(s.ExportObjects))
		r.Post(paths["object"], post(s.Object))
		r.Post(paths["requestReview"], post(s.RequestReview))
		r.Post(paths["approveReview"], post(s.ApproveReview))
		r.Post(paths["executeReview"], post(s.ExecuteReview))
		r.Post(paths["deploy"], post(s.Deploy))
		r.Post(paths["operate"], post(s.Operate))
	}
	r.Get(paths["capabilities"], get(s.Capabilities))
	r.Post(paths["effectivePermissions"], post(s.EffectivePermissions))
	r.Get(paths["authorization"], get(s.Authorization))
	r.Post(paths["previewChange"], post(s.PreviewChange))
	r.Post(paths["applyChange"], post(s.ApplyChange))
	r.Post(paths["createRole"], post(s.CreateRole))
	r.Post(paths["copyRole"], post(s.CopyRole))
	r.Post(paths["updateRole"], post(s.UpdateRole))
	r.Post(paths["createGroup"], post(s.CreateGroup))
	r.Post(paths["updateGroup"], post(s.UpdateGroup))
	r.Post(paths["grant"], post(s.Grant))
	r.Post(paths["withdraw"], change(s.Withdraw))
	r.Post(paths["delegate"], post(s.Delegate))
	r.Post(paths["withdrawLimit"], change(s.WithdrawLimit))
	r.Get(paths["members"], get(s.Members))
	r.Post(paths["addMember"], post(s.AddMember))
	r.Post(paths["updateMember"], change(s.UpdateMember))
	r.Get("/api/v1/me/events", events(ctx, s))
}

// Stream only invalidation notifications, never the session key or identity.
// Read from the bounded reader pool, and release it between probes.
func events(shutdown context.Context, s *app.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		version, err := s.SessionState(ctx)
		if err != nil {
			reply(w, nil, err)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Accel-Buffering", "no")
		control := http.NewResponseController(w)
		send := func(kind string) bool {
			if err := control.SetWriteDeadline(time.Now().Add(20 * time.Second)); err != nil {
				return false
			}
			if _, err := fmt.Fprintf(w, "event: %s\ndata: {}\n\n", kind); err != nil {
				return false
			}
			return control.Flush() == nil
		}
		if !send("ready") {
			return
		}
		poll := time.NewTicker(time.Second)
		defer poll.Stop()
		for i := 1; ; i++ {
			select {
			case <-ctx.Done():
				return
			case <-shutdown.Done():
				return
			case <-poll.C:
				current, err := s.SessionState(ctx)
				if err != nil {
					send("revoked")
					return
				}
				if current != version {
					send("changed")
					return
				}
				if i%10 == 0 && !send("keepalive") {
					return
				}
			}
		}
	}
}
