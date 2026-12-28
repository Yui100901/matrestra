package api

// LogTimelineQuery uses the exact visible sources selected on the service
// card. Each source and its deployment are re-authorized on every page.
type LogTimelineQuery struct {
	ProjectID string            `json:"projectId"`
	Service   string            `json:"service"`
	Sources   []LogRef          `json:"sources"`
	History   bool              `json:"history"`
	Before    *LogTimelinePoint `json:"before,omitempty"`
	From      int64             `json:"from,omitempty"`
	Until     int64             `json:"until,omitempty"`
	Filter    string            `json:"filter,omitempty"`
	Level     string            `json:"level,omitempty"`
}

// Event times are not unique, even within one container.
type LogTimelinePoint struct {
	At       int64  `json:"at"`
	SourceID string `json:"sourceId"`
	Sequence int64  `json:"sequence"`
}

type LogTimelineItem struct {
	SourceID string `json:"sourceId"`
	LogLine
}

type LogTimelinePage struct {
	Items  []LogTimelineItem `json:"items"`
	Before *LogTimelinePoint `json:"before,omitempty"`
	Unseen []string          `json:"unseen,omitempty"`
}
