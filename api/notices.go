package api

// Notice carries a reference, not a copy of sensitive measurements.
type Notice struct {
	ID      string `json:"id"`
	Cursor  int64  `json:"cursor"`
	NodeID  string `json:"nodeId"`
	EventID string `json:"eventId"`
	Field   string `json:"field"`
	Kind    string `json:"kind"`
	At      int64  `json:"at"`
	ReadAt  int64  `json:"readAt"`
}
type NoticeQuery struct {
	All    bool   `json:"all,omitempty"`
	Unread bool   `json:"unread,omitempty"`
	NodeID string `json:"nodeId"`
	Before int64  `json:"before"`
}
type NoticeList struct {
	Items []Notice `json:"items"`
	Next  int64    `json:"next"`
}
type MarkNotice struct {
	NodeID string `json:"nodeId"`
	ID     string `json:"id"`
}
