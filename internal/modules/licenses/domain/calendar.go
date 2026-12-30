package domain

import (
	"time"

	"github.com/Yui100901/matrestra/api"
)

const MaxMonths int64 = 1200

// The commercial calendar is independent of the server's local time zone
// and of any historical daylight saving rules.
var calendar = time.FixedZone("UTC+08:00", 8*60*60)

// ValidDuration requires exactly one positive unit. The action, not the
// sign of the amount, selects the permission and direction of the change.
func ValidDuration(seconds, months int64) bool {
	return months == 0 && seconds > 0 && seconds <= Latest/1000 ||
		seconds == 0 && months > 0 && months <= MaxMonths
}

// monthSpan measures a signed calendar shift in whole seconds. Clamp the
// day before constructing the date: adding a month directly to Jan 31
// normalizes into March. Keep 31 for the next consecutive renewal.
func monthSpan(base, months int64, anchor int) (int64, int) {
	t := time.UnixMilli(base).In(calendar)
	if anchor == 0 {
		anchor = t.Day()
	}
	last := time.Date(t.Year(), t.Month()+time.Month(months)+1, 0, 0, 0, 0, 0, calendar)
	end := time.Date(last.Year(), last.Month(), min(anchor, last.Day()), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), calendar)
	return (end.UnixMilli() - base) / 1000, anchor
}

func initialTerm(t api.LicenseTerms, now int64) (seconds int64, anchor int, ok bool) {
	if now <= 0 || now > Latest || !ValidDuration(t.DurationSeconds, t.DurationMonths) {
		return 0, 0, false
	}
	seconds = t.DurationSeconds
	if t.DurationMonths > 0 {
		seconds, anchor = monthSpan(now, t.DurationMonths, 0)
	}
	return seconds, anchor, CanAdd(now, seconds)
}

// A pending month has no fixed length yet. Keep the original unit until
// activation, or until shortening has reduced the pending term to zero.
func pendingTerm(v *api.License, c api.LicenseChange, now int64) bool {
	t := v.Terms
	if c.Months > 0 && t.DurationSeconds != 0 || c.Seconds > 0 && t.DurationMonths != 0 {
		return false
	}
	if c.Action == "renew" {
		t.DurationMonths += c.Months
		t.DurationSeconds += c.Seconds
		if _, _, ok := initialTerm(t, now); !ok {
			return false
		}
	} else {
		if t.DurationSeconds == 0 && t.DurationMonths == 0 {
			return false
		}
		t.DurationMonths = max(0, t.DurationMonths-c.Months)
		t.DurationSeconds = max(0, t.DurationSeconds-c.Seconds)
	}
	v.Terms = t
	return true
}

func changeTerm(v *api.License, c api.LicenseChange, now int64) bool {
	if v.State == "banned" || v.State == "revoked" || !ValidDuration(c.Seconds, c.Months) {
		return false
	}
	if v.ActivatedAt == 0 {
		return pendingTerm(v, c, now)
	}
	base, anchor := v.ExpiresAt, v.MonthAnchorDay
	if v.State == "expired" {
		if c.Action == "shorten" {
			return false
		}
		base, anchor = now, 0
	}
	if base <= 0 || base > Latest || v.Terms.DurationMonths != 0 {
		return false
	}
	seconds := c.Seconds
	if c.Months == 0 {
		anchor = 0
	} else if c.Action == "renew" {
		seconds, anchor = monthSpan(base, c.Months, anchor)
	} else {
		seconds, anchor = monthSpan(base, -c.Months, anchor)
		seconds = -seconds
	}
	if c.Action == "renew" {
		if !CanAdd(base, seconds) || v.Terms.DurationSeconds > Latest/1000-seconds {
			return false
		}
		v.ExpiresAt = base + seconds*1000
		v.Terms.DurationSeconds += seconds
	} else {
		if v.Terms.DurationSeconds == 0 {
			return false
		}
		v.ExpiresAt = max(now, base-seconds*1000)
		v.Terms.DurationSeconds = max(0, v.Terms.DurationSeconds-seconds)
	}
	v.MonthAnchorDay = anchor
	return true
}
