package domain

import (
	"regexp"

	"github.com/Yui100901/matrestra/api"
)

var inventoryID = regexp.MustCompile(`^LC-[0-9A-F]{16}$`)

// Remaining carries over only whole seconds that are still available at
// commit. Even a one-millisecond overlap with an offline grant blocks issue.
func Remaining(c api.LicenseCutover, now int64) int64 {
	if !inventoryID.MatchString(c.Reference) || c.PreviousState != "active" ||
		!c.RegistrationDenied || !c.HeartbeatDenied || !c.RenewalDenied ||
		c.StoppedAt <= 0 || c.StoppedAt > now || c.OfflineUntil <= 0 || c.OfflineUntil > now ||
		c.ExpiresAt <= now || c.ExpiresAt > Latest {
		return 0
	}
	return (c.ExpiresAt - now) / 1000
}

// CutoverReceipt checks the observed first deadline against the recorded
// stop window and whole seconds. Never infer a missing deadline from the
// current term, which can change after a renewal or shortening.
func CutoverReceipt(old api.LicenseCutover, issuedAt int64, event api.LicenseEvent) *api.LicenseCutoverReceipt {
	seconds := Remaining(old, issuedAt)
	if seconds == 0 || event.At != issuedAt || event.DurationSeconds != seconds || event.DurationMonths != 0 ||
		event.ExpiresAt != issuedAt+seconds*1000 {
		return nil
	}
	return &api.LicenseCutoverReceipt{
		IssuedAt: issuedAt, ExpiresAt: event.ExpiresAt, DurationSeconds: seconds,
		EarlyMillis: old.ExpiresAt - event.ExpiresAt,
	}
}
