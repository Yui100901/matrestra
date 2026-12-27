package api

type EventRecoveryQuery struct {
	Offset int `json:"offset"`
}

// StoppedEvent contains one window or personal subscription. Revision on
// that item is the current configuration revision. NodeRevision is its
// original target; CurrentRevision is the live node's revision.
type StoppedEvent struct {
	Name            string  `json:"name"`
	CurrentRevision int64   `json:"currentRevision"`
	Window          *Window `json:"window,omitempty"`
	Follow          *Follow `json:"follow,omitempty"`
}

type EventRecoveryPage struct {
	Items []StoppedEvent `json:"items"`
	More  bool           `json:"more"`
}

// Window is pinned to one node revision and a numeric property.
type Window struct {
	NodeID       string  `json:"nodeId"`
	NodeRevision int64   `json:"nodeRevision"`
	Key          string  `json:"key"`
	Revision     int64   `json:"revision"`
	Above        float64 `json:"above"`
	Below        float64 `json:"below"`
	Seconds      int64   `json:"seconds"`
	Enabled      bool    `json:"enabled"`
}

type WindowStatus struct {
	Policy Window `json:"policy"`
	State  string `json:"state"`
	Since  int64  `json:"since"`
	NextAt int64  `json:"nextAt"`
	Active bool   `json:"active"`
	Cycle  string `json:"cycle"`
}

// AlarmSnapshot records the numeric observation, unit and rule in force at
// transition time. Missing historical snapshots are never reconstructed.
type AlarmSnapshot struct {
	Value   float64 `json:"value"`
	Unit    string  `json:"unit"`
	Above   float64 `json:"above"`
	Below   float64 `json:"below"`
	Seconds int64   `json:"seconds"`
}

type DeviceEvent struct {
	Alarm          *AlarmSnapshot `json:"alarm,omitempty"`
	ID             string         `json:"id"`
	Cursor         int64          `json:"cursor"`
	NodeID         string         `json:"nodeId"`
	NodeRevision   int64          `json:"nodeRevision"`
	Capability     int64          `json:"capability"`
	Field          string         `json:"field"`
	Kind           string         `json:"kind"`
	At             int64          `json:"at"`
	SampledAt      int64          `json:"sampledAt"`
	FreshUntil     int64          `json:"freshUntil"`
	RecordID       string         `json:"recordId"`
	ValueJSON      string         `json:"valueJson"`
	Cycle          string         `json:"cycle"`
	PolicyRevision int64          `json:"policyRevision"`
}

type Follow struct {
	NodeID       string `json:"nodeId"`
	NodeRevision int64  `json:"nodeRevision"`
	Field        string `json:"field"`
	Revision     int64  `json:"revision"`
	Enabled      bool   `json:"enabled"`
}

type SubscriptionQuery struct {
	Offset  int    `json:"offset"`
	Keyword string `json:"keyword"`
}

type SubscriptionItem struct {
	Name   string `json:"name"`
	Follow Follow `json:"follow"`
	State  string `json:"state"`
	// Follow uses the current revision so the owner can still cancel.
	PreviousNodeRevision int64 `json:"previousNodeRevision,omitempty"`
}

type SubscriptionPage struct {
	Items   []SubscriptionItem `json:"items"`
	Active  int                `json:"active"`
	Pending int                `json:"pending"`
	Matched int                `json:"matched"`
	Next    int                `json:"next"`
}

type EventBoard struct {
	Windows []WindowStatus `json:"windows"`
	Follows []Follow       `json:"follows"`
	Fields  []string       `json:"fields"`
}
type FeedQuery struct {
	EventIDs   []string `json:"eventIds,omitempty"`
	All        bool     `json:"all,omitempty"`
	AlertsOnly bool     `json:"alertsOnly,omitempty"`
	NodeID     string   `json:"nodeId"`
	Field      string   `json:"field"`
	Before     int64    `json:"before"`
	Mine       bool     `json:"mine"`
}
type EventPage struct {
	OtherEvents bool          `json:"otherEvents,omitempty"`
	Items       []DeviceEvent `json:"items"`
	Next        int64         `json:"next"`
}
