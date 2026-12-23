package domain

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestLicenseIntervalsAndNoGifts(t *testing.T) {
	v := api.License{State: "inactive", Revision: 1, Generation: 1, Terms: api.LicenseTerms{DurationSeconds: 60}}
	change := func(at int64, action string, seconds int64) {
		t.Helper()
		next, ok := Change(v, api.LicenseChange{Action: action, Seconds: seconds}, at)
		if !ok || next.Revision != v.Revision+1 || next.Terms.DurationSeconds < 0 {
			t.Fatal(action, at)
		}
		v = next
	}
	change(1000, "renew", 30)
	if v.ActivatedAt != 0 || v.ExpiresAt != 0 || v.Terms.DurationSeconds != 90 {
		t.Fatal("renewal activated license")
	}
	change(2000, "shorten", 15)
	var ok bool
	v, ok = Activate(v, 3000)
	if !ok || v.ExpiresAt != 78000 || !Active(v, 3000) || Active(v, 2999) {
		t.Fatal("activation start")
	}
	again, ok := Activate(v, 4000)
	if !ok || again.ActivatedAt != v.ActivatedAt || again.ExpiresAt != v.ExpiresAt {
		t.Fatal("activation reset")
	}
	change(5000, "renew", 5)
	if v.ExpiresAt != 83000 || !Active(v, 82999) || Active(v, 83000) || State(v, 83000) != "expired" {
		t.Fatal("right edge")
	}
	if _, ok := Activate(v, 83000); ok {
		t.Fatal("restarted expired license")
	}
	change(83000, "renew", 8)
	if v.ExpiresAt != 91000 || v.ActivatedAt != 3000 {
		t.Fatal("boundary renewal")
	}
	change(92000, "renew", 1)
	if v.ExpiresAt != 93000 || v.ActivatedAt != 3000 {
		t.Fatal("gap credited")
	}
	change(92500, "revoke", 0)
	if Active(v, 92501) {
		t.Fatal("revoked still active")
	}
	change(94000, "restore", 0)
	if v.ExpiresAt != 93000 || v.State != "expired" {
		t.Fatal("restore credited time")
	}
	change(95000, "renew", 30)
	change(96000, "shorten", 1000000)
	if v.Terms.DurationSeconds != 0 || v.ExpiresAt != 96000 || Active(v, 96000) {
		t.Fatal("negative or live after shortening")
	}
	change(96001, "ban", 0)
	change(96002, "unban", 0)
	if v.State != "revoked" {
		t.Fatal("unban restored automatically")
	}
}
func TestLicenseInvalidTermAndOverflow(t *testing.T) {
	v := api.License{State: "inactive", Revision: 1, Generation: 1, Terms: api.LicenseTerms{DurationSeconds: 10}}
	for _, seconds := range []int64{0, -1, Latest, 1 << 62} {
		if _, ok := Change(v, api.LicenseChange{Action: "renew", Seconds: seconds}, 1); ok {
			t.Fatal("invalid renewal")
		}
	}
	if _, ok := Activate(v, Latest-1); ok {
		t.Fatal("overflow")
	}
	v, ok := Change(v, api.LicenseChange{Action: "shorten", Seconds: 100}, 1000)
	if !ok || v.Terms.DurationSeconds != 0 {
		t.Fatal("inactive shortening")
	}
	if _, ok := Activate(v, 2000); ok {
		t.Fatal("activated zero term")
	}
}
