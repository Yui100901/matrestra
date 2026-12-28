package domain

import (
	"strconv"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/internal/platform/calendar"
)

// Keep five-field cron plans intact. The two additional forms are explicit
// because neither a dated occurrence nor an elapsed interval is a cron rule.
const (
	oncePrefix  = "@once "
	everyPrefix = "@every "
	civilMinute = "2006-01-02T15:04"
)

func Once(spec string) bool     { return strings.HasPrefix(spec, oncePrefix) }
func Interval(spec string) bool { return strings.HasPrefix(spec, everyPrefix) }

// NextStart returns zero only when a one-time schedule is exhausted. An
// interval is anchored to the save (or a previous due instant), never to the
// worker's wake-up time, so outages and late sweeps cannot shift its phase.
func NextStart(spec, zone string, anchor, after int64) (int64, error) {
	if !Once(spec) && !Interval(spec) {
		return calendar.NextTick(spec, zone, time.UnixMilli(after))
	}
	if zone == "" || zone == "Local" || len(zone) > 80 || len(spec) > 128 {
		return 0, calendar.ErrInvalid
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return 0, calendar.ErrInvalid
	}
	if Interval(spec) {
		n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(spec, everyPrefix), "s"))
		if err != nil || n < 1 || n > 31536000 || spec != everyPrefix+strconv.Itoa(n)+"s" {
			return 0, calendar.ErrInvalid
		}
		step := int64(n) * 1000
		return anchor + max(int64(1), (after-anchor)/step+1)*step, nil
	}
	// Reject a daylight-saving gap. At a repeated local time use the earlier
	// occurrence consistently, even if this zone normally parses the later one.
	civil := strings.TrimPrefix(spec, oncePrefix)
	wall, err := time.Parse(civilMinute, civil)
	if err != nil || wall.Format(civilMinute) != civil || wall.Year() < 1971 {
		return 0, calendar.ErrInvalid
	}
	var first int64
	for _, shift := range []time.Duration{-24 * time.Hour, 0, 24 * time.Hour} {
		_, offset := wall.Add(shift).In(loc).Zone()
		at := wall.Add(-time.Duration(offset) * time.Second)
		if at.In(loc).Format(civilMinute) == civil && (first == 0 || at.UnixMilli() < first) {
			first = at.UnixMilli()
		}
	}
	if first == 0 {
		return 0, calendar.ErrInvalid
	}
	if first <= after {
		return 0, nil
	}
	return first, nil
}
