package app

import (
	"testing"
	"time"
)

// RFC 6238 appendix B, SHA-1 at t=59, six-digit authenticator display.
func TestAuthenticatorClock(t *testing.T) {
	seed := []byte("12345678901234567890")
	for _, tc := range []struct{ at, last, want int64 }{{29, 0, 0}, {30, 0, 1}, {59, 0, 1}, {60, 0, 1}, {89, 0, 1}, {90, 0, 0}, {59, 1, 0}, {60, 1, 0}} {
		got, err := matchingStep(seed, "287082", time.Unix(tc.at, 0), tc.last)
		if err != nil || got != tc.want {
			t.Fatalf("time=%d last=%d got=%d err=%v", tc.at, tc.last, got, err)
		}
	}
}
