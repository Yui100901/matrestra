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

func TestCutoverReceiptUsesObservedFirstIssue(t *testing.T) {
	const start int64 = 1798243200000
	old := api.LicenseCutover{Reference: "LC-01234567890ABCDE", PreviousState: "active",
		StoppedAt: start - 1, OfflineUntil: start, RegistrationDenied: true, HeartbeatDenied: true, RenewalDenied: true}
	event := api.LicenseEvent{At: start, ExpiresAt: start + 1000, DurationSeconds: 1}
	for _, delta := range []int64{0, 1, 475, 999} {
		old.ExpiresAt = start + 1000 + delta
		got := CutoverReceipt(old, start, event)
		if got == nil || *got != (api.LicenseCutoverReceipt{IssuedAt: start, ExpiresAt: start + 1000, DurationSeconds: 1, EarlyMillis: delta}) {
			t.Fatalf("early %d ms, got %+v", delta, got)
		}
	}
	for label, bad := range map[string]api.LicenseEvent{
		"missing":                 {},
		"late issue":              {At: start + 1, ExpiresAt: start + 1000, DurationSeconds: 1},
		"incorrect duration":      {At: start, ExpiresAt: start + 1000, DurationSeconds: 2},
		"later than old deadline": {At: start, ExpiresAt: start + 2000, DurationSeconds: 1},
		"within tolerance but not a whole second": {At: start, ExpiresAt: start + 1001, DurationSeconds: 1},
	} {
		if CutoverReceipt(old, start, bad) != nil {
			t.Error(label)
		}
	}
	old.ExpiresAt = start + 2000
	if CutoverReceipt(old, start, event) != nil {
		t.Error("one full second missing")
	}
	old.ExpiresAt = start + 1000
	old.OfflineUntil++
	if CutoverReceipt(old, start, event) != nil {
		t.Error("offline overlap")
	}
}
