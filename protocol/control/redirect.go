// Package control defines the public control client wire protocol.
package control

import (
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
)

var (
	label        = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	callbackPath = regexp.MustCompile(`^/[a-zA-Z0-9._~/-]*$`)
	custom       = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)+$`)
)

// Redirect checks one literal destination. Reject ambiguous browser URL normalization,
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
