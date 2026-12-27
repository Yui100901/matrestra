package app

import (
	"context"
	"strings"
)

type sourceKey struct{}

type sessionSource struct {
	system, browser string
}

// WithSessionSource retains only coarse, allowlisted display hints. Never
// use them for authorization, auditing identity or locating a session.
func WithSessionSource(ctx context.Context, agent string) context.Context {
	var source sessionSource
	has := func(product string) bool { return strings.Contains(agent, product) }
	switch {
	case has("Android"):
		source.system = "Android"
	case has("iPhone"), has("iPad"), has("iPod"):
		source.system = "iOS"
	case has("Windows NT"):
		source.system = "Windows"
	case has("Macintosh"):
		source.system = "macOS"
	case has("CrOS "):
		source.system = "ChromeOS"
	case has("Linux"):
		source.system = "Linux"
	}
	switch {
	case has("Edg/"), has("EdgiOS/"), has("EdgA/"), has("Edge/"):
		source.browser = "Edge"
	case has("Firefox/"), has("FxiOS/"):
		source.browser = "Firefox"
	case has("OPR/"), has("OPiOS/"):
		source.browser = "Opera"
	case has("Chrome/"), has("CriOS/"), has("Chromium/"):
		source.browser = "Chrome"
	case has("Safari/") && has("Version/"):
		source.browser = "Safari"
	}
	return context.WithValue(ctx, sourceKey{}, source)
}
