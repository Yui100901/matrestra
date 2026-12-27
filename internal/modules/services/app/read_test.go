package app

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestLatestHealth(t *testing.T) {
	good := api.ServiceObservation{At: 11, Quality: "good"}
	slow := api.ServiceObservation{At: 9, Quality: "good", Cause: "latency"}
	offline := api.ServiceObservation{At: 8, Quality: "bad", Cause: "unreachable"}
	inactive := api.ServiceObservation{At: 10, Quality: "unavailable", Cause: "inactive"}
	for _, tc := range []struct {
		want  string
		last  int64
		items []api.ServiceObservation
	}{
		{"pending", 0, nil}, {"pending", 11, []api.ServiceObservation{good}},
		{"healthy", 11, []api.ServiceObservation{good, good}},
		{"unhealthy", 11, []api.ServiceObservation{good, slow}},
		{"offline", 11, []api.ServiceObservation{offline, good}},
		{"offline", 10, []api.ServiceObservation{inactive, offline}},
		{"unavailable", 11, []api.ServiceObservation{inactive, good}},
	} {
		if state, last := health(2, tc.items); state != tc.want || last != tc.last {
			t.Errorf("want %v at %d, got %v at %d", tc.want, tc.last, state, last)
		}
	}
}
