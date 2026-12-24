// Package domain validates public redirects and least-privilege application scopes.
package domain

import (
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/fields"
)

var (
	label        = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	callbackPath = regexp.MustCompile(`^/[a-zA-Z0-9._~/-]*$`)
	custom       = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)+$`)
)

// Use one literal destination. Reject ambiguous browser URL normalization,
// query injection, fragments, credentials and wildcard hosts at registration.
func Redirect(raw string) bool {
	if len(raw) > 1024 || strings.ContainsAny(raw, "?#%@\\") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Opaque != "" || u.String() != raw || !callbackPath.MatchString(u.Path) || path.Clean(u.Path) != u.Path {
		return false
	}
	switch u.Scheme {
	case "https", "http":
		if u.Host == "" || strings.HasSuffix(u.Host, ":") {
			return false
		}
		if p := u.Port(); p != "" {
			n, err := strconv.Atoi(p)
			if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != p {
				return false
			}
		}
		host := u.Hostname()
		if u.Scheme == "http" {
			return u.Port() != "" && (host == "127.0.0.1" || host == "::1")
		}
		if len(host) > 253 {
			return false
		}
		for _, part := range strings.Split(host, ".") {
			if !label.MatchString(part) {
				return false
			}
		}
		return true
	default:
		return custom.MatchString(u.Scheme) && u.Host == "" && raw == u.Scheme+":"+u.Path
	}
}

func Registration(r api.ClientRegistration) bool {
	if !fields.Name(r.Name) {
		return false
	}
	switch r.Kind {
	case "public":
		return r.MachineID == "" && Redirect(r.RedirectURI)
	case "machine":
		return r.MachineID != "" && r.RedirectURI == ""
	}
	return false
}

func selects(items []api.ClientField, allowEvent bool) bool {
	if len(items) > 32 {
		return false
	}
	for i, f := range items {
		kind, key, _ := strings.Cut(f.Field, ".")
		if !fields.Key(f.Role) || !fields.Key(key) || slices.Contains(items[:i], f) || (kind != "property" && (!allowEvent || kind != "event")) {
			return false
		}
	}
	return true
}

func Scope(g api.ClientScope) bool {
	if g.MemberID == "" || g.ProjectID == "" || g.InstanceID == "" || g.BindingRevision < 1 || g.StartsAt < 0 || g.ExpiresAt <= g.StartsAt || g.ExpiresAt > 253402300799000 ||
		g.RatePerMinute < 1 || g.RatePerMinute > 6000 || g.Quota < 1 || g.Quota > 1_000_000_000 || g.TimeoutSeconds < 1 || g.TimeoutSeconds > 3600 ||
		len(g.Operations) > 16 || len(g.Operations)+len(g.Properties)+len(g.Events) == 0 || !selects(g.Properties, false) || !selects(g.Events, true) {
		return false
	}
	for i, o := range g.Operations {
		if !fields.Key(o.Key) || o.Version < 1 || !fields.Payload(o.Inputs) || len(o.Outputs) > 32 {
			return false
		}
		for _, prior := range g.Operations[:i] {
			if prior.Key == o.Key && prior.Version == o.Version {
				return false
			}
		}
		for j, k := range o.Outputs {
			if !fields.Key(k) || slices.Contains(o.Outputs[:j], k) {
				return false
			}
		}
	}
	return true
}

// A client can narrow an input domain or omit optional parameters. It cannot
// drop a requirement, substitute a unit or add fields to the published result.
func Operation(want api.ClientOperation, o api.SceneOperation) bool {
	if o.Source != "APP" || o.Disabled || o.Ref.Key != want.Key || o.Ref.Version != want.Version || !fields.Payload(want.Inputs) {
		return false
	}
	specs := map[string]api.FieldSpec{}
	for _, f := range o.Inputs {
		specs[f.Key] = f
	}
	for _, f := range want.Inputs {
		base, ok := specs[f.Key]
		if !ok || base.Required && !f.Required || !fields.Contains(base, f) {
			return false
		}
		delete(specs, f.Key)
	}
	for _, f := range specs {
		if f.Required {
			return false
		}
	}
	for _, k := range want.Outputs {
		if !slices.ContainsFunc(o.Outputs, func(v api.FieldSpec) bool { return k == v.Key }) {
			return false
		}
	}
	return true
}
