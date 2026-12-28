package domain

import (
	"testing"
	"time"
)

func TestOpsTiming(t *testing.T) {
	start := time.Date(2026, 1, 1, 12, 25, 21, 350000000, time.UTC).UnixMilli()
	for _, spec := range []string{"@every 0s", "@every 31536001s", "@every 01s", "@every 2m", "@every +1s",
		"@once 2026-02-30T12:30", "@once 2026-03-08T02:30", "@once 2026-01-01", "bad"} {
		if _, err := NextStart(spec, "America/New_York", start, start); err == nil {
			t.Fatal("invalid date, DST gap or interval", spec)
		}
	}
	for _, zone := range []string{"", "Local", "not-a-zone"} {
		if _, err := NextStart("@every 1s", zone, start, start); err == nil {
			t.Fatal("invalid zone", zone)
		}
	}
	at, err := NextStart("@once 2026-11-01T01:30", "America/New_York", start, start)
	if err != nil || at != time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC).UnixMilli() {
		t.Fatal("ambiguous local minute should use the first occurrence", at, err)
	}
	if next, err := NextStart("@once 2026-11-01T01:30", "America/New_York", start, at); err != nil || next != 0 {
		t.Fatal("one-time rule repeated", next, err)
	}
	for _, delta := range []int64{-100000, 0, 36999, 37000, 94500, 100000000} {
		at, err := NextStart("@every 37s", "UTC", start, start+delta)
		if err != nil || at <= start+delta || at <= start || (at-start)%37000 != 0 || at-37000 > start+max(delta, 0) {
			t.Fatal("interval drift", delta, at, err)
		}
	}
}
