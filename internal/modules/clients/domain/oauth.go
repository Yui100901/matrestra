package domain

import (
	"encoding/base64"
	"regexp"
)

var (
	identifier = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,96}$`)
	state      = regexp.MustCompile(`^[a-zA-Z0-9._~-]{16,256}$`)
	verifier   = regexp.MustCompile(`^[a-zA-Z0-9._~-]{43,128}$`)
)

func Identifier(id string) bool { return identifier.MatchString(id) }
func Verifier(v string) bool    { return verifier.MatchString(v) }

// Require a canonical, unpadded S256 challenge. Never fall back to plain.
func Challenge(s, nonce string) bool {
	if len(s) != 43 || !state.MatchString(nonce) {
		return false
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(s)
	return err == nil && len(b) == 32 && base64.RawURLEncoding.EncodeToString(b) == s
}
