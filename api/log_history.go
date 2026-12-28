package api

// LogHistoryQuery locates a page within one source revision. Before is the
// exclusive line sequence returned by the previous page, never a host cursor.
type LogHistoryQuery struct {
	LogRef
	Before int64  `json:"before,omitempty"`
	From   int64  `json:"from,omitempty"`
	Until  int64  `json:"until,omitempty"`
	Filter string `json:"filter,omitempty"`
	Level  string `json:"level,omitempty"`
}

type LogHistoryPage struct {
	Lines  []LogLine `json:"lines"`
	Before int64     `json:"before,omitempty"`
}
