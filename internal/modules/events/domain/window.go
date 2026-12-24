// Package domain implements the hysteresis of one monitored field. Processing
// time drives the duration. A delayed reading cannot backdate a hot period.
package domain

import (
	"github.com/Yui100901/matrestra/api"
	"math"
)

type Window struct {
	Status    api.WindowStatus
	Last      api.Reading
	Recovered string
}
type Change struct {
	Kind    string
	Cycle   string
	Reading api.Reading
}

func Valid(p api.Window, f api.FieldSpec) bool {
	return f.Key == p.Key && (f.Type == "number" || f.Type == "integer") &&
		!math.IsInf(p.Above, 0) && !math.IsInf(p.Below, 0) && p.Above > p.Below &&
		p.Seconds > 0 && p.Seconds <= 86400 && (f.Maximum == nil || p.Above < *f.Maximum) && (f.Minimum == nil || p.Below > *f.Minimum)
}
func New(p api.Window) Window {
	state := "waiting"
	if !p.Enabled {
		state = "disabled"
	}
	return Window{Status: api.WindowStatus{Policy: p, State: state}}
}

// Tick gives expiry precedence over the timer, even after restart. An open
// alarm survives a gap: only a trusted value below the lower bound rearms it.
func (w *Window) Tick(now int64) []Change {
	s := &w.Status
	if !s.Policy.Enabled || s.NextAt == 0 || s.NextAt > now {
		return nil
	}
	if w.Last.FreshUntil <= now {
		w.Recovered = ""
		s.State, s.Since, s.NextAt = "stale", 0, 0
		return []Change{{"expired", s.Cycle, w.Last}}
	}
	if s.State == "pending" && now >= s.Since+s.Policy.Seconds*1000 {
		s.State, s.Active, s.NextAt = "active", true, w.Last.FreshUntil
		return []Change{{"sustained", s.Cycle, w.Last}}
	}
	return nil
}
func (w *Window) Observe(r api.Reading, value float64, now int64) []Change {
	s := &w.Status
	if !s.Policy.Enabled || r.Kind != "property" || r.Key != s.Policy.Key || r.Quality != "good" ||
		r.Disposition != "current" || r.FreshUntil <= now || r.SampledAt > now || r.Cursor <= w.Last.Cursor ||
		math.IsInf(value, 0) || math.IsNaN(value) {
		return nil
	}
	var changes []Change
	// A recovery at the exact deadline cannot open a late alarm against the
	// replaced value. An overdue expiry must still break continuity.
	if w.Last.FreshUntil <= now {
		changes = w.Tick(now)
	}
	if s.State == "stale" {
		changes = append(changes, Change{"fresh", s.Cycle, r})
		if !s.Active {
			s.Cycle = ""
		}
	}
	w.Last = r
	s.NextAt = r.FreshUntil
	switch {
	case s.Active:
		s.State = "active"
		if value < s.Policy.Below {
			w.Recovered = s.Cycle
			changes = append(changes, Change{"recovery", s.Cycle, r})
			s.Active, s.State, s.Since, s.Cycle = false, "normal", 0, ""
		}
	case value > s.Policy.Above:
		w.Recovered = ""
		if s.State != "pending" {
			s.Since, s.Cycle = now, r.ID
		}
		s.State = "pending"
		s.NextAt = min(r.FreshUntil, s.Since+s.Policy.Seconds*1000)
		changes = append(changes, w.Tick(now)...)
	default:
		s.State, s.Since, s.Cycle = "normal", 0, ""
	}
	return changes
}
