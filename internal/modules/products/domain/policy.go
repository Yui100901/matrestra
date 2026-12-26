// Package domain contains release ordering and feature admission predicates.
package domain

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
)

var key = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)

func Name(s string) bool {
	return s != "" && strings.TrimSpace(s) == s && utf8.ValidString(s) && utf8.RuneCountInString(s) <= 80 && strings.IndexFunc(s, unicode.IsControl) < 0
}

func Features(items []api.ProductFeature) bool {
	if items == nil || len(items) > 128 {
		return false
	}
	unique := map[string]bool{}
	for _, f := range items {
		if !key.MatchString(f.Key) || unique[f.Key] || !Name(f.Label) || f.Capability < 1 || f.Capability > 2147483647 || f.Local && f.HighRisk {
			return false
		}
		unique[f.Key] = true
		switch f.Access {
		case "free":
			if f.SeatMode != "" || f.Entitlement != "" {
				return false
			}
		case "licensed":
			if !key.MatchString(f.Entitlement) || !slices.Contains([]string{"binding", "seat"}, f.SeatMode) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// Compare actual publication time. Release order is the stable tie-breaker
// when two releases were committed in the same clock millisecond.
func Supported(p api.Product, v, min api.Release) bool {
	if p.ID == "" || p.State != "active" || v.ProductID != p.ID || v.State != "published" || v.PublishedAt <= 0 || v.Order < 1 {
		return false
	}
	if p.Minimum == "" {
		return true
	}
	if min.ID != p.Minimum || min.ProductID != p.ID || min.Order < 1 || min.PublishedAt <= 0 {
		return false
	}
	return v.PublishedAt > min.PublishedAt || v.PublishedAt == min.PublishedAt && v.Order >= min.Order
}

// ExpandsAccess compares effective requirements, not labels or display order.
// A new capability or a different entitlement can admit a new set of callers.
// Removing a capability or tightening its requirements only needs confirmation.
func ExpandsAccess(p api.Product, next []api.ProductFeature, grace bool) bool {
	if grace && !p.Grace {
		return true
	}
	previous := make(map[string]api.ProductFeature, len(p.Features))
	for _, f := range p.Features {
		previous[f.Key] = f
	}
	for _, f := range next {
		v, ok := previous[f.Key]
		if !ok || v.Capability != f.Capability || !v.Local && f.Local || v.HighRisk && !f.HighRisk {
			return true
		}
		if v.Access == "licensed" && (f.Access == "free" || v.Entitlement != f.Entitlement || v.SeatMode == "seat" && f.SeatMode != "seat") {
			return true
		}
	}
	return false
}
