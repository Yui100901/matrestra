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

func TestLocationSummary(t *testing.T) {
	addresses := []api.ServiceAddress{
		{ID: "a", Label: "primary", Source: "https", Target: "https://internal.invalid"},
		{ID: "b", Label: "backup", Source: "http"},
		{ID: "c", Label: "host", Source: "ssh", Target: "private-node-id"},
	}
	items := locations(addresses, []api.ServiceObservation{
		{Target: "b", Quality: "bad", Cause: "status", Status: 503},
		{Target: "removed", Quality: "bad", Cause: "timeout"},
		{Target: "a", Quality: "good", Status: 200},
	})
	if len(items) != 3 || items[0].Target != addresses[0].Target || items[2].Target != "" || items[0].Health != "healthy" || items[0].Latest.Status != 200 ||
		items[1].Health != "unhealthy" || items[1].Latest.Status != 503 ||
		items[2].Health != "pending" || items[2].Latest != nil {
		t.Fatal(items)
	}
}
