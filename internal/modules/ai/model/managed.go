package model

import (
	"encoding/json"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/egress"
)

const Chat = "chat-completions"

var dnsLabel = regexp.MustCompile("^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$")
var apiPath = regexp.MustCompile("^/[a-zA-Z0-9._:/~-]+$")

func onlineURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" ||
		!apiPath.MatchString(u.Path) || path.Clean(u.Path) != u.Path || u.String() != raw || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return false
		}
	}
	host := strings.ToLower(u.Hostname())
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == "" && ip.Unmap().IsGlobalUnicast() && !ip.Unmap().IsPrivate()
	}
	if len(host) > 253 || !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") {
		return false
	}
	for _, part := range strings.Split(host, ".") {
		if !dnsLabel.MatchString(part) {
			return false
		}
	}
	return true
}

// Each read produces an immutable, per-space catalog. A trusted installation
// can have private destinations, which never become available to online rows.
func (c *Catalog) Extend(items []api.AssistantEndpoint, version int64) (*Catalog, error) {
	if version == 0 && len(items) == 0 {
		return c, nil
	}
	rows := make([]entry, 0, len(items))
	for _, item := range items {
		if item.Adapter != Chat || !onlineURL(item.Endpoint) {
			return nil, ErrConfiguration
		}
		rows = append(rows, entry{ID: item.ID, Model: item.Model, Endpoint: item.Endpoint, TimeoutMS: item.TimeoutMS})
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return nil, ErrConfiguration
	}
	next, err := New(string(raw), nil)
	if err != nil {
		return nil, err
	}
	next.client.Transport.(*http.Transport).DialContext = (egress.Dialer{}).DialContext
	next.revision = digest([]any{c.Revision(), version, items})
	next.preset = c
	// An operator must not shadow any host-defined destination. If a later
	// install adds a duplicate alias, keep the installed entry and leave the
	// online row in storage so its owner can remove the conflict.
	combined := c.Models()
	for _, m := range next.models {
		if c != nil && c.urls[m.ID] != "" {
			continue
		}
		combined = append(combined, m)
	}
	next.models = combined
	if c != nil {
		for id, endpoint := range c.urls {
			next.urls[id] = endpoint
		}
	}
	return next, nil
}
