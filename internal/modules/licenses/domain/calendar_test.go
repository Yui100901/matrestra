package domain

import (
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
)

func calendarTime(t *testing.T, stamp string) int64 {
	t.Helper()
	v, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		t.Fatal(err)
	}
	return v.UnixMilli()
}

func TestLicenseCalendarActivation(t *testing.T) {
	for _, tc := range []struct {
		start, end string
		months     int64
	}{
		{"2027-01-31T23:59:59.987+08:00", "2027-02-28T23:59:59.987+08:00", 1},
		{"2028-01-30T00:00:00.001+08:00", "2028-02-29T00:00:00.001+08:00", 1},
		{"2028-02-29T13:15:17+08:00", "2029-02-28T13:15:17+08:00", 12},
		{"2027-01-31T17:45:12.123Z", "2027-02-28T17:45:12.123Z", 1}, // Feb 1 to Mar 1 locally
		{"2027-02-28T16:05:07Z", "2027-03-31T16:05:07Z", 1},         // Mar 1 to Apr 1 locally
		{"2027-12-31T12:34:56.789Z", "2028-02-29T12:34:56.789Z", 2},
		{"2027-10-01T12:00:00Z", "2127-10-01T12:00:00Z", MaxMonths},
	} {
		start, end := calendarTime(t, tc.start), calendarTime(t, tc.end)
		v, ok := Activate(api.License{State: "open", Terms: api.LicenseTerms{DurationMonths: tc.months}}, start)
		if !ok || v.ActivatedAt != start || v.ExpiresAt != end || v.Terms.DurationMonths != 0 ||
			v.Terms.DurationSeconds != (end-start)/1000 || !Active(v, end-1) || Active(v, end) {
			t.Fatalf("%s + %d months = %+v", tc.start, tc.months, v)
		}
		if again, ok := Activate(v, start+1); !ok || again.ExpiresAt != end || again.MonthAnchorDay != v.MonthAnchorDay {
			t.Fatal("repeat activation changed the anniversary")
		}
	}
}

func TestLicenseCalendarChanges(t *testing.T) {
	at := func(date string) int64 { return calendarTime(t, date+"T08:09:10.999+08:00") }
	start := at("2027-01-31")
	v, ok := Activate(api.License{State: "open", Terms: api.LicenseTerms{DurationMonths: 1}}, start)
	if !ok {
		t.Fatal("activation")
	}
	check := func(now, want string, action string, months, seconds int64, day int) {
		t.Helper()
		v, ok = Change(v, api.LicenseChange{Action: action, Months: months, Seconds: seconds}, at(now))
		if !ok || v.ActivatedAt != start || v.ExpiresAt != at(want) || v.MonthAnchorDay != day || v.Terms.DurationMonths != 0 {
			t.Fatalf("%s %s + %d months %d seconds = %+v", action, now, months, seconds, v)
		}
	}
	check("2027-02-01", "2027-03-31", "renew", 1, 0, 31)
	check("2027-02-02", "2027-02-28", "shorten", 1, 0, 31)
	check("2027-02-03", "2027-03-31", "renew", 1, 0, 31)
	if v.Terms.DurationSeconds != 59*86400 {
		t.Fatal("anchor drift", v.Terms)
	}
	check("2027-02-04", "2027-03-30", "shorten", 0, 86400, 0)
	check("2027-02-05", "2027-04-30", "renew", 1, 0, 30)
	check("2027-02-06", "2027-05-30", "renew", 1, 0, 30)
	check("2027-06-12", "2027-07-12", "renew", 1, 0, 12)
	if v.Terms.DurationSeconds != (at("2027-05-30")-start)/1000+30*86400 {
		t.Fatal("renewal credited an expired gap")
	}
	check("2027-06-13", "2027-06-13", "shorten", MaxMonths, 0, 12)
	if v.State != "expired" || v.Terms.DurationSeconds != 0 {
		t.Fatal("shortening below zero", v)
	}
	check("2027-06-13", "2027-07-13", "renew", 1, 0, 13)
}

func TestLicenseCalendarPendingAndBounds(t *testing.T) {
	v := api.License{State: "inactive", Terms: api.LicenseTerms{DurationMonths: 1}}
	for _, amount := range []int64{-1, 0, MaxMonths + 1, 1 << 62} {
		if _, ok := Activate(api.License{State: "open", Terms: api.LicenseTerms{DurationMonths: amount}}, 1); ok {
			t.Fatal("invalid activation", amount)
		}
		if _, ok := Change(v, api.LicenseChange{Action: "renew", Months: amount}, 1); ok {
			t.Fatal("invalid renewal", amount)
		}
	}
	for _, bad := range []api.LicenseChange{
		{Action: "renew", Months: MaxMonths}, {Action: "renew", Seconds: 1},
		{Action: "shorten", Seconds: 1}, {Action: "renew", Seconds: 1, Months: 1},
	} {
		if _, ok := Change(v, bad, 1); ok {
			t.Fatal("accepted pending change", bad)
		}
	}
	if _, ok := Activate(v, Latest-1000); ok {
		t.Fatal("overflow")
	}
	v, ok := Change(v, api.LicenseChange{Action: "shorten", Months: 2}, 1)
	if !ok || v.Terms.DurationMonths != 0 {
		t.Fatal("shortening")
	}
	if _, ok := Activate(v, 2); ok {
		t.Fatal("zero-length term")
	}
	v, ok = Change(v, api.LicenseChange{Action: "renew", Seconds: 60}, 3)
	if !ok || v.Terms.DurationSeconds != 60 {
		t.Fatal("re-fund empty term")
	}
	if _, ok := Change(v, api.LicenseChange{Action: "shorten", Months: 1}, 4); ok {
		t.Fatal("assumed a fixed number of seconds per month")
	}
}
