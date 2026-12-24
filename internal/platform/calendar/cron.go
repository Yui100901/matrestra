package calendar

import (
	"errors"
	"github.com/robfig/cron/v3"
	"strings"
	"time"
	_ "time/tzdata"
)

var ErrInvalid = errors.New("invalid schedule")

// NextTick handles IANA daylight transitions and advances from the present.
// Dates missed while the module is stopped do not accrue a backlog.
func NextTick(spec, zone string, after time.Time) (int64, error) {
	if zone == "" || zone == "Local" || len(zone) > 80 || len(spec) > 128 || len(strings.Fields(spec)) != 5 || strings.Contains(spec, "=") {
		return 0, ErrInvalid
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return 0, ErrInvalid
	}
	schedule, err := cron.ParseStandard(spec)
	if err != nil {
		return 0, ErrInvalid
	}
	next := schedule.Next(after.In(loc))
	if next.IsZero() || !next.After(after) {
		return 0, ErrInvalid
	}
	return next.UnixMilli(), nil
}
