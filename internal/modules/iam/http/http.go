// Package iamhttp adapts identity operations to first-party, same-origin HTTP.
package iamhttp

import (
	"context"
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

func issue[I any](fn func(context.Context, I) (string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in I
		if !httpx.Decode(w, r, &in) {
			return
		}
		token, err := fn(app.WithSessionSource(r.Context(), r.UserAgent()), in)
		if err == nil {
			cookie(w, r, token)
		}
		httpx.Reply(w, api.Done{OK: err == nil}, err)
	}
}

func Mount(ctx context.Context, r chi.Router, s *app.Service) {
	paths := map[string]string{}
	for _, e := range api.Endpoints {
		paths[e.Name] = e.Path
	}
	r.Get(paths["setup"], httpx.Get(s.Setup))
	r.Post(paths["bootstrap"], httpx.Change(s.Bootstrap))
	r.Post(paths["login"], issue(s.Login))
	r.Get(paths["me"], httpx.Get(s.Me))
	r.Post(paths["logout"], func(w http.ResponseWriter, r *http.Request) {
		err := s.Logout(r.Context())
		if err == nil {
			cookie(w, r, "")
		}
		httpx.Reply(w, api.Done{OK: err == nil}, err)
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
		httpx.Reply(w, api.Done{OK: err == nil}, err)
	})
	r.Post(paths["skipPasswordPrompt"], func(w http.ResponseWriter, r *http.Request) {
		err := s.SkipPasswordPrompt(r.Context())
		httpx.Reply(w, api.Done{OK: err == nil}, err)
	})
	r.Post(paths["switchSpace"], issue(s.Switch))
	r.Get(paths["sessions"], httpx.Get(s.Sessions))
	r.Post(paths["revoke"], httpx.Change(s.Revoke))
	r.Post(paths["spaceDetail"], httpx.Post(s.SpaceDetail))
	r.Post(paths["spaceLifecycle"], httpx.Post(s.SpaceLifecycle))
	r.Post(paths["spacePreview"], httpx.Post(s.SpacePreview))
	r.Post(paths["spaceReview"], httpx.Post(s.SpaceReview))
	r.Post(paths["spaceApply"], httpx.Post(s.SpaceApply))
	r.Post(paths["renameSpace"], httpx.Change(s.RenameSpace))
	r.Post(paths["createSpace"], httpx.Post(s.CreateSpace))
	r.Get(paths["audit"], httpx.Get(s.Audit))
	r.Post(paths["auditSearch"], httpx.Post(s.SearchAudit))
	if s.HasObjects() {
		r.Post(paths["objects"], httpx.Post(s.Objects))
		r.Post(paths["objectCount"], httpx.Post(s.ObjectCount))
		r.Post(paths["exportObjects"], httpx.Post(s.ExportObjects))
		r.Post(paths["object"], httpx.Post(s.Object))
		r.Post(paths["requestReview"], httpx.Post(s.RequestReview))
		r.Post(paths["approveReview"], httpx.Post(s.ApproveReview))
		r.Post(paths["executeReview"], httpx.Post(s.ExecuteReview))
		r.Post(paths["deploy"], httpx.Post(s.Deploy))
		r.Post(paths["operate"], httpx.Post(s.Operate))
	}
	r.Get(paths["capabilities"], httpx.Get(s.Capabilities))
	r.Post(paths["effectivePermissions"], httpx.Post(s.EffectivePermissions))
	r.Post(paths["authorizationView"], httpx.Post(s.AuthorizationView))
	r.Get(paths["authorization"], httpx.Get(s.Authorization))
	r.Post(paths["previewChange"], httpx.Post(s.PreviewChange))
	r.Get(paths["authenticator"], httpx.Get(s.Authenticator))
	r.Post(paths["beginAuthenticator"], httpx.Post(s.BeginAuthenticator))
	r.Post(paths["enableAuthenticator"], httpx.Change(s.EnableAuthenticator))
	r.Post(paths["cancelAuthenticator"], httpx.Change(s.CancelAuthenticator))
	r.Post(paths["disableAuthenticator"], httpx.Change(s.DisableAuthenticator))
	r.Post(paths["cancelConfirmation"], httpx.Change(s.CancelConfirmation))
	r.Post(paths["applyChange"], httpx.Post(s.ApplyChange))
	r.Post(paths["createRole"], httpx.Post(s.CreateRole))
	r.Post(paths["copyRole"], httpx.Post(s.CopyRole))
	r.Post(paths["updateRole"], httpx.Post(s.UpdateRole))
	r.Post(paths["createGroup"], httpx.Post(s.SubmitGroup))
	r.Post(paths["updateGroup"], httpx.Post(s.SubmitGroupUpdate))
	r.Post(paths["grant"], httpx.Post(s.Grant))
	r.Post(paths["withdraw"], httpx.Change(s.Withdraw))
	r.Post(paths["delegate"], httpx.Post(s.Delegate))
	r.Post(paths["withdrawLimit"], httpx.Change(s.WithdrawLimit))
	r.Get(paths["members"], httpx.Get(s.Members))
	r.Post(paths["addMember"], httpx.Post(s.AddMember))
	r.Post(paths["renameMember"], httpx.Change(s.RenameMember))
	r.Post(paths["memberPasswordPreview"], httpx.Change(s.PreviewMemberPassword))
	r.Post(paths["memberPasswordReview"], httpx.Post(s.ReviewMemberPassword))
	r.Post(paths["memberPasswordApply"], httpx.Change(s.ApplyMemberPassword))
	r.Post(paths["updateMember"], httpx.Change(s.UpdateMember))
	r.Get("/api/v1/me/events", events(ctx, s))
}

// Stream only invalidation notifications, never the session key or identity.
// Read from the bounded reader pool, and release it between probes.
func events(shutdown context.Context, s *app.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		version, err := s.SessionState(ctx)
		if err != nil {
			httpx.Reply(w, nil, err)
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
				if current.Identity != version.Identity {
					send("changed")
					return
				}
				if current.Modules != version.Modules && !send("modules") {
					return
				}
				if current.Spaces != version.Spaces && !send("spaces") {
					return
				}
				version = current
				if i%10 == 0 && !send("keepalive") {
					return
				}
			}
		}
	}
}
