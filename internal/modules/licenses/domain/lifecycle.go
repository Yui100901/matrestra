// Package domain defines commercial time, independent of any connection,
// device session or lease. Timestamps use Unix milliseconds.
package domain

import (
	"slices"

	"github.com/Yui100901/matrestra/api"
)

const Latest int64 = 253402300799999

func CanAdd(base, seconds int64) bool {
	return base > 0 && seconds > 0 && seconds <= (Latest-base)/1000
}
func Valid(p api.Product, t api.LicenseTerms, now int64) bool {
	_, _, valid := initialTerm(t, now)
	return valid && t.BindingLimit >= 0 && t.SeatLimit >= 0 && t.BindingLimit <= 2147483647 && t.SeatLimit <= 2147483647 &&
		ValidEntitlements(p, t.Entitlements)
}

// Use the same explicit product allowlist for issuance and adjustment.
// An existing subscription must never be timed again just to change its features.
func ValidEntitlements(p api.Product, keys []string) bool {
	if p.State != "active" || len(keys) == 0 || len(keys) > 128 {
		return false
	}
	seen := map[string]bool{}
	for _, key := range keys {
		if key == "" || seen[key] || !slices.ContainsFunc(p.Features, func(f api.ProductFeature) bool { return f.Access == "licensed" && f.Entitlement == key }) {
			return false
		}
		seen[key] = true
	}
	return true
}

func State(v api.License, now int64) string {
	switch v.State {
	case "revoked", "banned", "cleaned":
		return v.State
	case "open", "active", "inactive", "expired":
	default:
		return "unavailable"
	}
	if v.ActivatedAt == 0 {
		return "inactive"
	}
	if v.ExpiresAt <= now {
		return "expired"
	}
	return "active"
}
func Stored(v api.License) string {
	switch v.State {
	case "active", "inactive", "expired":
		return "open"
	default:
		return v.State
	}
}
func Active(v api.License, now int64) bool {
	return v.ArchivedAt == 0 && v.ActivatedAt > 0 && v.ActivatedAt <= now && State(v, now) == "active"
}

// Activate fixes the original start exactly once. Additional bindings never
// reset it. The caller changes the revision along with the binding.
func Activate(v api.License, now int64) (api.License, bool) {
	if Active(v, now) {
		return v, true
	}
	seconds, anchor, ok := initialTerm(v.Terms, now)
	if v.ArchivedAt != 0 || State(v, now) != "inactive" || !ok {
		return v, false
	}
	v.Terms.DurationSeconds, v.Terms.DurationMonths = seconds, 0
	v.MonthAnchorDay = anchor
	v.ActivatedAt = now
	v.ExpiresAt = now + seconds*1000
	v.State = "active"
	return v, true
}

// Change computes a preview or an effect from the same authoritative time.
// A newly funded interval after expiry has no old seats.
func Change(v api.License, c api.LicenseChange, now int64) (api.License, bool) {
	v.State = State(v, now)
	if v.State == "cleaned" || v.State == "unavailable" || now < v.ChangedAt {
		return v, false
	}
	if v.ArchivedAt != 0 {
		switch c.Action {
		case "unarchive":
			v.ArchivedAt = 0
		case "cleanup":
			if c.Before <= v.ArchivedAt || c.Before > now {
				return v, false
			}
			v.Hint = ""
			v.State = "cleaned"
			v.Generation++
			v.Terms = api.LicenseTerms{Entitlements: []string{}}
			v.MonthAnchorDay = 0
		default:
			return v, false
		}
	} else {
		switch c.Action {
		case "renew", "shorten":
			if !changeTerm(&v, c, now) {
				return v, false
			}
		case "unbind":
			if v.State != "active" && v.State != "expired" {
				return v, false
			}
		case "transfer":
			if !Active(v, now) {
				return v, false
			}
		case "reconfirm":
			if !Active(v, now) {
				return v, false
			}
			v.Generation++
		case "entitlements":
			if v.State == "revoked" || v.State == "banned" || len(c.Entitlements) == 0 || len(c.Entitlements) > 128 {
				return v, false
			}
			// Ignore ordering, including on licenses issued by older clients.
			before, after := slices.Clone(v.Terms.Entitlements), slices.Clone(c.Entitlements)
			slices.Sort(before)
			slices.Sort(after)
			if after[0] == "" || len(slices.Compact(after)) != len(after) || slices.Equal(before, after) {
				return v, false
			}
			v.Terms.Entitlements = after
		case "limits":
			if c.Limits == nil || v.State == "revoked" || v.State == "banned" || c.Limits.BindingLimit < 0 || c.Limits.SeatLimit < 0 ||
				c.Limits.BindingLimit > 2147483647 || c.Limits.SeatLimit > 2147483647 ||
				c.Limits.BindingLimit == v.Terms.BindingLimit && c.Limits.SeatLimit == v.Terms.SeatLimit {
				return v, false
			}
			v.Terms.BindingLimit = c.Limits.BindingLimit
			v.Terms.SeatLimit = c.Limits.SeatLimit
		case "revoke":
			if v.State == "revoked" || v.State == "banned" {
				return v, false
			}
			v.State = "revoked"
			v.Generation++
		case "restore":
			if v.State != "revoked" {
				return v, false
			}
			v.State = "open"
			v.Generation++
		case "ban":
			if v.State == "banned" {
				return v, false
			}
			v.State = "banned"
			v.Generation++
		case "unban":
			if v.State != "banned" {
				return v, false
			}
			v.State = "revoked"
			v.Generation++
		case "archive":
			if v.State != "expired" && v.State != "revoked" && v.State != "banned" {
				return v, false
			}
			v.ArchivedAt = now
			v.Generation++
		default:
			return v, false
		}
	}
	v.State = State(v, now)
	v.Revision++
	v.ChangedAt = now
	return v, true
}
