package clientshttp

import (
	"context"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"

	"github.com/Yui100901/matrestra/internal/modules/clients/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/go-chi/chi/v5"
)

func Open(ctx context.Context, r chi.Router, s *app.Service) {
	r.Route("/open/v1", func(r chi.Router) {
		r.Use(secure)
		resources(r, s)
		r.Get("/events", resource(events(ctx, s)))
		r.Get("/oauth/authorize", authorize(s))
		r.Post("/oauth/token", token(s))
		r.Post("/oauth/revoke", revoke(s))
	})
}

// Same trust boundary as IAM. Ignore forwarded addresses and schemes. The
// external router has no middleware that can turn an IAM cookie into access.
func secure(next http.Handler) http.Handler {
	csrf := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Pragma", "no-cache")
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		if r.TLS == nil && !net.ParseIP(host).IsLoopback() || csrf.Check(r) != nil {
			httpx.Fail(w, http.StatusForbidden, "permission_denied")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func oauthError(w http.ResponseWriter, err error) {
	code, status := "server_error", http.StatusInternalServerError
	switch {
	case errors.Is(err, access.ErrInvalid):
		code, status = "invalid_request", 400
	case errors.Is(err, access.ErrDenied), errors.Is(err, access.ErrConflict):
		code, status = "invalid_grant", 400
	case errors.Is(err, access.ErrSession):
		code, status = "invalid_client", 401
		w.Header().Set("WWW-Authenticate", `Basic realm="control"`)
	case errors.Is(err, access.ErrLimit):
		code, status = "temporarily_unavailable", 429
		w.Header().Set("Retry-After", "60")
	}
	httpx.JSON(w, status, map[string]string{"error": code})
}

func exact(v url.Values, keys ...string) bool {
	if len(v) != len(keys) {
		return false
	}
	for _, k := range keys {
		if len(v[k]) != 1 || v.Get(k) == "" {
			return false
		}
	}
	return true
}

func authorize(s *app.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if len(r.URL.RawQuery) > 4096 || len(r.Header.Values("Authorization")) != 0 {
			oauthError(w, access.ErrInvalid)
			return
		}
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || !exact(q, "response_type", "client_id", "scope", "redirect_uri", "code_challenge", "code_challenge_method", "state") {
			oauthError(w, access.ErrInvalid)
			return
		}
		id, err := s.Begin(r.Context(), app.Authorization{ClientID: q.Get("client_id"), Scope: q.Get("scope"), RedirectURI: q.Get("redirect_uri"),
			ResponseType: q.Get("response_type"), Method: q.Get("code_challenge_method"), Challenge: q.Get("code_challenge"), State: q.Get("state")})
		if err != nil {
			oauthError(w, err)
			return
		}
		w.Header().Set("Location", "/console/authorize?request="+url.QueryEscape(id))
		w.WriteHeader(http.StatusSeeOther)
	}
}

func form(r *http.Request) (url.Values, error) {
	typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || typ != "application/x-www-form-urlencoded" || len(r.Header.Values("Content-Type")) != 1 || len(r.Header.Values("Authorization")) > 1 || r.URL.RawQuery != "" {
		return nil, access.ErrInvalid
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 8193))
	if err != nil || len(b) > 8192 {
		return nil, access.ErrInvalid
	}
	q, err := url.ParseQuery(string(b))
	if err != nil {
		return nil, access.ErrInvalid
	}
	return q, nil
}

func token(s *app.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, err := form(r)
		if err != nil {
			oauthError(w, err)
			return
		}
		in := app.Exchange{GrantType: q.Get("grant_type")}
		switch in.GrantType {
		case "authorization_code":
			if !exact(q, "grant_type", "client_id", "code", "redirect_uri", "code_verifier") || len(r.Header.Values("Authorization")) != 0 {
				oauthError(w, access.ErrInvalid)
				return
			}
			in.ClientID, in.Code, in.RedirectURI, in.Verifier = q.Get("client_id"), q.Get("code"), q.Get("redirect_uri"), q.Get("code_verifier")
		case "client_credentials":
			if !exact(q, "grant_type", "scope") {
				oauthError(w, access.ErrInvalid)
				return
			}
			var ok bool
			in.ClientID, in.ClientSecret, ok = r.BasicAuth()
			if !ok || in.ClientSecret == "" {
				oauthError(w, access.ErrSession)
				return
			}
			in.Scope = q.Get("scope")
		default:
			httpx.JSON(w, 400, map[string]string{"error": "unsupported_grant_type"})
			return
		}
		out, err := s.Token(r.Context(), in)
		if err != nil {
			oauthError(w, err)
			return
		}
		httpx.JSON(w, 200, out)
	}
}

func revoke(s *app.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, err := form(r)
		if err != nil {
			oauthError(w, err)
			return
		}
		if len(q["token_type_hint"]) == 1 && q.Get("token_type_hint") == "access_token" {
			q.Del("token_type_hint")
		}
		in := app.Revocation{Token: q.Get("token")}
		if len(r.Header.Values("Authorization")) != 0 {
			var ok bool
			in.ClientID, in.ClientSecret, ok = r.BasicAuth()
			if !ok || in.ClientSecret == "" || !exact(q, "token") {
				oauthError(w, access.ErrSession)
				return
			}
		} else if exact(q, "client_id", "token") {
			in.ClientID = q.Get("client_id")
		} else {
			oauthError(w, access.ErrInvalid)
			return
		}
		if err := s.Revoke(r.Context(), in); err != nil {
			oauthError(w, err)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
}
