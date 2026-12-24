package api

type ComparisonNodes struct {
	NodeIDs []string `json:"nodeIds"`
}
type ComparisonField struct {
	Key  string `json:"key"`
	Unit string `json:"unit"`
}
type ComparisonOptions struct {
	NodeID   string            `json:"nodeId"`
	Revision int64             `json:"revision"`
	Name     string            `json:"name"`
	Fields   []ComparisonField `json:"fields"`
}

// The server resolves the current capability and unit for each selection.
// A member needs historical access to every source in the request.
type ObservationSource struct {
	Revision int64  `json:"revision"`
	NodeID   string `json:"nodeId"`
	Key      string `json:"key"`
}
type CompareReadings struct {
	Sources []ObservationSource `json:"sources"`
	Minutes int                 `json:"minutes"`
}
type ReadingSeries struct {
	ObservationSource
	Name    string    `json:"name"`
	Samples []Reading `json:"samples"`
	More    bool      `json:"more"`
	// Only the most recent trusted, fresh sample in the window may participate.
	Current  *Reading `json:"current,omitempty"`
	Excluded string   `json:"excluded"`
}
type ReadingComparison struct {
	From       int64           `json:"from"`
	To         int64           `json:"to"`
	Unit       string          `json:"unit"`
	Series     []ReadingSeries `json:"series"`
	Count      int             `json:"count"`
	Difference string          `json:"difference"`
}
