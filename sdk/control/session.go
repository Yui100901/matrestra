// Package control implements application access to Matrestra's public API.
// It never uses a management cookie, device identity or commercial license.
package control

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
)

var (
	ErrConfig   = errors.New("control client configuration invalid")
	ErrDenied   = errors.New("control grant denied or expired")
	ErrCallback = errors.New("unexpected authorization callback")
)

// Config is provisioned by the operator. Origin is a trusted HTTPS origin,
// or a literal loopback address for a local exercise.
type Config struct {
	Origin, AppID, GrantID string
	Transport              http.RoundTripper
}

func (c Config) valid() bool {
	u, err := url.Parse(c.Origin)
	if err != nil || u == nil || u.User != nil || u.Hostname() == "" || c.Origin != u.Scheme+"://"+u.Host || c.AppID == "" || c.GrantID == "" {
		return false
	}
	return u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "::1") && u.Port() != ""
}
func (c Config) client() *http.Client {
	return &http.Client{Transport: c.Transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func (c Config) context(ctx context.Context) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, c.client())
}

// Session keeps the bearer in memory. The service may revoke the scope
// before ExpiresAt. A caller must never assume expiry proves authorization.
type Session struct {
	config    Config
	token     string
	machine   bool
	ExpiresAt time.Time
}

func (*Session) String() string   { return "[control session]" }
func (*Session) GoString() string { return "[control session]" }

func (c Config) session(t *oauth2.Token, machine bool) (*Session, error) {
	if t == nil || t.AccessToken == "" || !strings.EqualFold(t.TokenType, "Bearer") || t.RefreshToken != "" || t.Extra("scope") != c.GrantID || t.Expiry.IsZero() {
		return nil, ErrDenied
	}
	return &Session{config: c, token: t.AccessToken, machine: machine, ExpiresAt: t.Expiry}, nil
}

// Machine is for confidential server processes only. The long-lived
// credential is not retained in a Session or sent as a resource bearer.
func (c Config) Machine(ctx context.Context, secret string) (*Session, error) {
	if !c.valid() || secret == "" {
		return nil, ErrConfig
	}
	conf := clientcredentials.Config{ClientID: c.AppID, ClientSecret: secret, Scopes: []string{c.GrantID},
		TokenURL: c.Origin + "/open/v1/oauth/token", AuthStyle: oauth2.AuthStyleInHeader}
	token, err := conf.Token(c.context(ctx))
	if err != nil {
		return nil, ErrDenied
	}
	return c.session(token, true)
}

// Revoke accepts an empty secret for a public client. Release the Session
// after this call. A failed request does not establish remote revocation.
func (s *Session) Revoke(ctx context.Context, secret string) error {
	if s == nil || s.token == "" || s.machine != (secret != "") {
		return ErrConfig
	}
	v := url.Values{"token": {s.token}}
	if !s.machine {
		v.Set("client_id", s.config.AppID)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.config.Origin+"/open/v1/oauth/revoke", strings.NewReader(v.Encode()))
	if err != nil {
		return ErrConfig
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if s.machine {
		req.SetBasicAuth(s.config.AppID, secret)
	}
	resp, err := s.config.client().Do(req)
	if err != nil {
		return ErrDenied
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ErrDenied
	}
	return nil
}
