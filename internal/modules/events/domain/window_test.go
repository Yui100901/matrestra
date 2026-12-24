package domain

import (
	"github.com/Yui100901/matrestra/api"
	"math"
	"testing"
)

func TestContinuousHighAndHysteresis(t *testing.T) {
	p := api.Window{Key: "temp", Above: 30, Below: 28, Seconds: 60, Enabled: true}
	w := New(p)
	var seq int64
	sample := func(at int64, v float64, want string) {
		t.Helper()
		seq++
		changes := w.Observe(api.Reading{ID: "reading", Cursor: seq, Key: "temp", Kind: "property", Quality: "good", Disposition: "current", SampledAt: at, FreshUntil: at + 120000}, v, at)
		if want == "" && len(changes) != 0 || want != "" && (len(changes) != 1 || changes[0].Kind != want) {
			t.Fatal(at, changes, w.Status)
		}
	}
	sample(1000, 31, "")
	sample(60999, 30, "")
	sample(61000, 31, "")
	if w.Tick(120999) != nil {
		t.Fatal("early")
	}
	sample(121000, 31, "sustained")
	sample(130000, 35, "")
	sample(140000, 28, "")
	if ev := w.Tick(260000); len(ev) != 1 || ev[0].Kind != "expired" || !w.Status.Active {
		t.Fatal("stale", ev)
	}
	if w.Tick(360000) != nil {
		t.Fatal("repeat stale")
	}
	sample(361000, 31, "fresh")
	sample(362000, 27, "recovery")
	sample(363000, 31, "")
	if ev := w.Tick(423000); len(ev) != 1 || ev[0].Kind != "sustained" {
		t.Fatal("rearmed", ev)
	}
}
func TestExpiryWinsAndHistoryNeverRefreshes(t *testing.T) {
	p := api.Window{Key: "temp", Above: 30, Below: 28, Seconds: 60, Enabled: true}
	f := api.FieldSpec{Key: "temp", Type: "number"}
	if !Valid(p, f) {
		t.Fatal("valid threshold")
	}
	for _, low := range []float64{30, 31, math.NaN(), math.Inf(-1)} {
		bad := p
		bad.Below = low
		if Valid(bad, f) {
			t.Fatal(low)
		}
	}
	w := New(p)
	v := api.Reading{ID: "first", Cursor: 1, Key: "temp", Kind: "property", Quality: "good", Disposition: "current", SampledAt: 1, FreshUntil: 60001}
	w.Observe(v, 31, 1)
	v.Cursor = 2
	v.Disposition = "history"
	v.FreshUntil = 120001
	if len(w.Observe(v, 32, 30000)) > 0 || w.Last.Cursor != 1 {
		t.Fatal("untrusted")
	}
	if change := w.Tick(60001); len(change) != 1 || change[0].Kind != "expired" || w.Status.Active {
		t.Fatal(change)
	}
	v.Disposition = "current"
	v.SampledAt = 70001
	v.FreshUntil = 200000
	w.Observe(v, 31, 70001)
	if len(w.Tick(120001)) != 0 || w.Status.Active {
		t.Fatal("gap counted")
	}
	if change := w.Tick(130001); len(change) != 1 || change[0].Kind != "sustained" {
		t.Fatal(change)
	}
}
