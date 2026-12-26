package domain

import (
	"fmt"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestRemainingAtSimulatedWindows(t *testing.T) {
	const start int64 = 1798243200000
	const hour = 3600000
	for i, row := range []struct {
		previous                  string
		deadline, offset, seconds int64
	}{
		{"active", start + 2*hour, hour, 3600},
		{"active", start + 7*24*hour, 24 * hour, 518400},
		{"active", start + 600000, hour, 0},
		{"active", start - hour, hour, 0},
		{"unactivated", 0, hour, 0},
		{"revoked", start + 7*24*hour, hour, 0},
		{"active", 0, hour, 0},
	} {
		now := start + row.offset
		old := api.LicenseCutover{Reference: fmt.Sprintf("LC-%016X", i+1), PreviousState: row.previous,
			ExpiresAt: row.deadline, StoppedAt: now, OfflineUntil: now,
			RegistrationDenied: true, HeartbeatDenied: true, RenewalDenied: true}
		if got := Remaining(old, now); got != row.seconds {
			t.Errorf("S%02d: got %d, expected %d seconds", i+1, got, row.seconds)
		}
		if Remaining(old, now-1) != 0 {
			t.Errorf("S%02d: early transfer", i+1)
		}
	}
}
