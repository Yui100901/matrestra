package app

import (
	"strconv"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestInboxWindowAndReadFilter(t *testing.T) {
	var items []api.NotificationItem
	for i := 0; i < 500; i++ {
		item := api.NotificationItem{ID: strconv.Itoa(i), Source: "mounts", Target: "host", Kind: "high", At: int64(i), Level: "warning"}
		items = include(items, item)
		items = include(items, item)
	}
	if len(items) != inboxLimit || items[0].At != 499 || items[199].At != 300 {
		t.Fatal("latest subscribed window not retained")
	}
	items[1].ReadAt = 9
	result := api.NotificationInboxPage{Items: items}
	filter(&result, api.NotificationInboxQuery{State: "read", Source: "mounts", Level: "warning"})
	if result.Unread != 199 || result.Total != 200 || len(result.Items) != 1 || result.Items[0].At != 498 {
		t.Fatal(result)
	}
}

func TestInboxSameClock(t *testing.T) {
	var items []api.NotificationItem
	v := api.NotificationItem{Source: "mounts", ID: "event", Target: "a", Kind: "high", At: 101}
	items = include(items, v)
	v.Kind = "recovered"
	items = include(items, v)
	v.Target = "b"
	items = include(items, v)
	v.ID = "other"
	items = include(items, v)
	if len(items) != 4 {
		t.Fatal("simultaneous mount events or recovery collapsed")
	}
	for i := 1; i < len(items); i++ {
		if items[i-1].ID <= items[i].ID {
			t.Fatal("unstable ordering")
		}
	}
}
