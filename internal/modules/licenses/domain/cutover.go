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
