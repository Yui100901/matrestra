// Package model contains the only network adapter for AI. Host presets and
// managed HTTPS endpoints are combined independently for each space.
package model

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
)

var ErrConfiguration = errors.New("model_configuration")

type entry struct {
	ID        string `json:"id"`
	Model     string `json:"model"`
	Endpoint  string `json:"endpoint"`
	TimeoutMS int    `json:"timeoutMs"`
}

type Catalog struct {
	preset   *Catalog
	models   []api.AssistantModel
	urls     map[string]string
	client   *http.Client
	revision string
}

var name = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_./:-]{0,127}$`)
var alias = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,47}$`)

func digest(v any) string {
	b, _ := json.Marshal(v)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// New returns no partially usable configuration on error. No proxy credentials,
// cookies, automatic redirects, or caller-supplied endpoints are supported.
func New(raw string, roots *x509.CertPool) (*Catalog, error) {
	if len(raw) > 32768 {
		return nil, ErrConfiguration
	}
	if strings.TrimSpace(raw) == "" {
		raw = "[]"
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	var rows []entry
	if dec.Decode(&rows) != nil || dec.Decode(new(any)) != io.EOF || rows == nil || len(rows) > 8 {
		return nil, ErrConfiguration
	}
	c := &Catalog{models: []api.AssistantModel{}, urls: map[string]string{}, revision: digest(rows)}
	for _, r := range rows {
		u, err := url.Parse(r.Endpoint)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(r.Endpoint, "#") || u.Opaque != "" || len(r.Endpoint) > 2048 || u.Path == "" || !alias.MatchString(r.ID) || !name.MatchString(r.Model) || r.TimeoutMS < 100 || r.TimeoutMS > 30000 || c.urls[r.ID] != "" {
			return nil, ErrConfiguration
		}
		// Changing the destination or model always requires a new vault binding.
		target := "model." + digest([3]string{r.ID, r.Model, r.Endpoint})
		c.models = append(c.models, api.AssistantModel{ID: r.ID, Model: r.Model, Host: u.Host, Target: target, TimeoutMS: r.TimeoutMS})
		c.urls[r.ID] = r.Endpoint
	}
	c.client = &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{Proxy: nil, MaxResponseHeaderBytes: 32768, DisableCompression: true, DisableKeepAlives: true,
			TLSHandshakeTimeout: 5 * time.Second, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}},
	}
	return c, nil
}

func (c *Catalog) Revision() string {
	if c == nil {
		return ""
	}
	return c.revision
}
func (c *Catalog) Models() []api.AssistantModel {
	if c == nil {
		return []api.AssistantModel{}
	}
	return append([]api.AssistantModel{}, c.models...)
}

func (c *Catalog) Select(order api.AssistantOrder) ([]api.AssistantModel, error) {
	if c == nil || order.Catalog != c.revision || order.IDs == nil || len(order.IDs) > len(c.models) || order.BudgetMS < 500 || order.BudgetMS > 25000 {
		return nil, ErrConfiguration
	}
	out := make([]api.AssistantModel, 0, len(order.IDs))
	for _, id := range order.IDs {
		for _, m := range out {
			if id == m.ID {
				return nil, ErrConfiguration
			}
		}
		if c.urls[id] == "" {
			return nil, ErrConfiguration
		}
		for _, m := range c.models {
			if m.ID == id {
				out = append(out, m)
				break
			}
		}
	}
	return out, nil
}
