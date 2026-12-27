package app

import "github.com/Yui100901/matrestra/api"

func pending(v api.DeviceOverviewItem) bool {
	return v.State == "new" || v.State == "invited" || v.State == "pending"
}

func abnormal(v api.DeviceOverviewItem) bool {
	return v.Connection == "offline" || v.Connection == "disconnected" || v.Freshness == "stale" || v.ActiveAlerts != nil && *v.ActiveAlerts > 0
}

var overviewFilters = map[string]func(api.DeviceOverviewItem) bool{
	"abnormal":      abnormal,
	"":              func(api.DeviceOverviewItem) bool { return true },
	"pending":       pending,
	"active":        func(v api.DeviceOverviewItem) bool { return v.State == "active" },
	"inactive":      func(v api.DeviceOverviewItem) bool { return v.State != "" && !pending(v) && v.State != "active" },
	"online":        func(v api.DeviceOverviewItem) bool { return v.Connection == "online" },
	"offline":       func(v api.DeviceOverviewItem) bool { return v.Connection == "offline" },
	"disconnected":  func(v api.DeviceOverviewItem) bool { return v.Connection == "disconnected" },
	"fresh":         func(v api.DeviceOverviewItem) bool { return v.Freshness == "fresh" },
	"stale":         func(v api.DeviceOverviewItem) bool { return v.Freshness == "stale" },
	"waiting":       func(v api.DeviceOverviewItem) bool { return v.Freshness == "waiting" },
	"never":         func(v api.DeviceOverviewItem) bool { return v.Freshness == "never" },
	"unread":        func(v api.DeviceOverviewItem) bool { return v.Unread != nil && v.Unread.Records > 0 },
	"alerts":        func(v api.DeviceOverviewItem) bool { return v.Unread != nil && v.Unread.Alerts > 0 },
	"activeAlerts":  func(v api.DeviceOverviewItem) bool { return v.ActiveAlerts != nil && *v.ActiveAlerts > 0 },
	"subscriptions": func(v api.DeviceOverviewItem) bool { return v.Subscriptions != nil && *v.Subscriptions > 0 },
}

func tally(out *api.DeviceOverview, v api.DeviceOverviewItem) {
	out.Devices++
	if v.State != "" || v.Freshness != "" || v.ActiveAlerts != nil {
		if out.Abnormal == nil {
			out.Abnormal = new(int)
		}
		if abnormal(v) {
			*out.Abnormal++
		}
	}
	if v.State != "" {
		if out.Access == nil {
			out.Access = &api.DeviceAccessTotals{}
		}
		switch {
		case pending(v):
			out.Access.Pending++
		case v.State == "active":
			out.Access.Active++
		default:
			out.Access.Inactive++
		}
		switch v.Connection {
		case "online":
			out.Access.Online++
		case "offline":
			out.Access.Offline++
		case "disconnected":
			out.Access.Disconnected++
		}
	}
	if v.Freshness != "" {
		if out.Readings == nil {
			out.Readings = &api.DeviceReadingTotals{}
		}
		switch v.Freshness {
		case "fresh":
			out.Readings.Fresh++
		case "stale":
			out.Readings.Stale++
		case "waiting":
			out.Readings.Waiting++
		case "never":
			out.Readings.Never++
		}
	}
	if v.Unread != nil {
		out.Inbox.Records += v.Unread.Records
		out.Inbox.Alerts += v.Unread.Alerts
		if v.Unread.Records > 0 {
			out.Inbox.Devices++
		}
		if v.Unread.Alerts > 0 {
			out.Inbox.AlertDevices++
		}
	}
	if v.ActiveAlerts != nil {
		if out.ActiveAlerts == nil {
			out.ActiveAlerts = new(int)
		}
		*out.ActiveAlerts += *v.ActiveAlerts
	}
	if v.Subscriptions != nil {
		if out.Subscriptions == nil {
			out.Subscriptions = new(int)
		}
		*out.Subscriptions += *v.Subscriptions
	}
}
