package api

// DeviceOverviewQuery pages the device rows only. Totals always describe the
// entire authorized inventory at the same point in time.
type DeviceOverviewQuery struct {
	GroupID     string `json:"groupId,omitempty"`
	NodeID      string `json:"nodeId,omitempty"`
	Connection  string `json:"connection,omitempty"`
	Filter      string `json:"filter"`
	Keyword     string `json:"keyword"`
	Offset      int    `json:"offset"`
	SummaryOnly bool   `json:"summaryOnly"`
}

type DeviceOverviewGroup struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Revision int64  `json:"revision"`
	Targets  int    `json:"targets,omitempty"`
}

type DeviceUnread struct {
	Records int `json:"records"`
	Alerts  int `json:"alerts"`
}

type DeviceInboxTotals struct {
	DeviceUnread
	Devices      int `json:"devices"`
	AlertDevices int `json:"alertDevices"`
}

type DeviceAccessTotals struct {
	Pending      int `json:"pending"`
	Active       int `json:"active"`
	Inactive     int `json:"inactive"`
	Online       int `json:"online"`
	Offline      int `json:"offline"`
	Disconnected int `json:"disconnected"`
}

type DeviceReadingTotals struct {
	Fresh   int `json:"fresh"`
	Stale   int `json:"stale"`
	Waiting int `json:"waiting"`
	Never   int `json:"never"`
}

// Missing dimensions mean unavailable, not zero. Only the recipient's
// current, independently authorized projections are included.
type DeviceOverviewItem struct {
	// Only the present generation's trusted reports count. Nil means no
	// readable source. Zero means that source has no current report.
	LastReportedAt    *int64        `json:"lastReportedAt,omitempty"`
	CanReadActions    bool          `json:"canReadActions,omitempty"`
	CanReadAlarms     bool          `json:"canReadAlarms,omitempty"`
	SelectionRevision int64         `json:"selectionRevision,omitempty"`
	CanReadNode       bool          `json:"canReadNode,omitempty"`
	NodeID            string        `json:"nodeId"`
	Name              string        `json:"name,omitempty"`
	State             string        `json:"state,omitempty"`
	Connection        string        `json:"connection,omitempty"`
	Freshness         string        `json:"freshness,omitempty"`
	Events            bool          `json:"events,omitempty"`
	Unread            *DeviceUnread `json:"unread,omitempty"`
	ActiveAlerts      *int          `json:"activeAlerts,omitempty"`
	Subscriptions     *int          `json:"subscriptions,omitempty"`
}

type DeviceOverview struct {
	Groups        []DeviceOverviewGroup `json:"groups,omitempty"`
	Abnormal      *int                  `json:"abnormal,omitempty"`
	At            int64                 `json:"at"`
	Devices       int                   `json:"devices"`
	Access        *DeviceAccessTotals   `json:"access,omitempty"`
	Readings      *DeviceReadingTotals  `json:"readings,omitempty"`
	Inbox         *DeviceInboxTotals    `json:"inbox,omitempty"`
	ActiveAlerts  *int                  `json:"activeAlerts,omitempty"`
	Subscriptions *int                  `json:"subscriptions,omitempty"`
	Matched       int                   `json:"matched"`
	Items         []DeviceOverviewItem  `json:"items"`
	Next          int                   `json:"next"`
}
