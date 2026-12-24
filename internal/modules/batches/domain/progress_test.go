package domain

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestPartition(t *testing.T) {
	for n := 0; n < 128; n++ {
		var items []api.BatchItem
		for i, k := range []string{"succeeded", "failed", "skipped", "unknown", "waiting", "received", "unexpected"} {
			if n&(1<<i) != 0 {
				items = append(items, api.BatchItem{State: k})
			}
		}
		v := Counts(items)
		if v.Total != v.Succeeded+v.Failed+v.Skipped+v.Unknown+v.Waiting+v.InFlight || (Outcome(v) == "success") != (n == 1) {
			t.Fatal(n, v)
		}
	}
}
