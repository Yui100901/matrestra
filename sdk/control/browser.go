package control

import (
	"context"
	"crypto/rand"
	"net/url"
	"strings"
	"sync"

	"golang.org/x/oauth2"

	protocol "github.com/Yui100901/matrestra/protocol/control"
)

// Login is one attempt. Send URL() to the system browser. Keep the verifier
// in the originating process and discard the attempt after one callback.
type Login struct {
	mu              sync.Mutex
	server          Config
	config          oauth2.Config
	verifier, state string
}

func (c Config) Begin(redirect string) (*Login, error) {
	if !c.valid() {
		return nil, ErrConfig
	}
	if !protocol.Redirect(redirect) {
		return nil, ErrConfig
	}
	config := oauth2.Config{ClientID: c.AppID, Scopes: []string{c.GrantID}, RedirectURL: redirect, Endpoint: oauth2.Endpoint{
		AuthURL: c.Origin + "/open/v1/oauth/authorize", TokenURL: c.Origin + "/open/v1/oauth/token", AuthStyle: oauth2.AuthStyleInParams}}
	return &Login{server: c, config: config, verifier: oauth2.GenerateVerifier(), state: rand.Text()}, nil
}

func (l *Login) URL() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.verifier == "" {
		return ""
	}
	return l.config.AuthCodeURL(l.state, oauth2.S256ChallengeOption(l.verifier))
}
func (*Login) String() string   { return "[browser login]" }
func (*Login) GoString() string { return "[browser login]" }

// Complete expects the full callback URI delivered by the operating system.
// An unknown callback must not consume a legitimate pending login.
func (l *Login) Complete(ctx context.Context, callback string) (*Session, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	base, query, ok := strings.Cut(callback, "?")
	if !ok || base != l.config.RedirectURL || l.verifier == "" || len(query) > 2048 || strings.Contains(callback, "#") {
		return nil, ErrCallback
	}
	v, err := url.ParseQuery(query)
	if err != nil || len(v) != 2 || len(v["state"]) != 1 || v.Get("state") != l.state {
		return nil, ErrCallback
	}
	if len(v["error"]) == 1 {
		l.verifier = ""
		return nil, ErrDenied
	}
	if len(v["code"]) != 1 || v.Get("code") == "" {
		return nil, ErrCallback
	}
	proof := l.verifier
	l.verifier = ""
	token, err := l.config.Exchange(l.server.context(ctx), v.Get("code"), oauth2.VerifierOption(proof))
	if err != nil {
		return nil, ErrDenied
	}
	return l.server.session(token, false)
}
