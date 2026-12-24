package calendar

import (
	"errors"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/robfig/cron/v3"
)

var ErrInvalid = errors.New("invalid schedule")

// NextTick handles IANA daylight transitions and advances from the present.
// Dates missed while the module is stopped do not accrue a backlog.
func NextTick(spec, zone string, after time.Time) (int64, error) {
	schedule, loc, err := parse(spec, zone)
	if err != nil {
		return 0, err
	}
	next := schedule.Next(after.In(loc))
	if next.IsZero() || !next.After(after) {
		return 0, ErrInvalid
	}
	return next.UnixMilli(), nil
}

func location(zone string) (*time.Location, error) {
	if zone == "" || zone == "Local" || len(zone) > 80 {
		return nil, ErrInvalid
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, ErrInvalid
	}
	return loc, nil
}

func parse(spec, zone string) (cron.Schedule, *time.Location, error) {
	if len(spec) > 128 || len(strings.Fields(spec)) != 5 || strings.Contains(spec, "=") {
		return nil, nil, ErrInvalid
	}
	loc, err := location(zone)
	if err != nil {
		return nil, nil, err
	}
	schedule, err := cron.ParseStandard(spec)
	if err != nil {
		return nil, nil, ErrInvalid
	}
	return schedule, loc, nil
}
