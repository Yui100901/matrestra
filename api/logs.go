package api

type LogRef struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
}
type LogSource struct {
	RetentionDays      int    `json:"retentionDays,omitempty"`
	Follow             bool   `json:"follow,omitempty"`
	ProjectID          string `json:"projectId,omitempty"`
	DeploymentID       string `json:"deploymentId,omitempty"`
	DeploymentRevision int64  `json:"deploymentRevision,omitempty"`
	LogRef
	Name            string `json:"name"`
	Kind            string `json:"kind"`
	Target          string `json:"target"`
	Selector        string `json:"selector"`
	Enabled         bool   `json:"enabled"`
	NotifyCollector bool   `json:"notifyCollector,omitempty"`
}
type LogSummary struct {
	LogSource
	// Latest provider attempt for this exact source revision. Cached reads,
	// opens and subscription renewals never advance these timestamps.
	CollectionState string `json:"collectionState"`
	AttemptedAt     int64  `json:"attemptedAt,omitempty"`
	CollectedAt     int64  `json:"collectedAt,omitempty"`
	CanFilter       bool   `json:"canFilter"`
	CanExport       bool   `json:"canExport"`
	CanManage       bool   `json:"canManage"`
	Available       bool   `json:"available"`
}
type LogSources struct {
	Items []LogSummary `json:"items"`
	Kinds []string     `json:"kinds"`
}
type LogReview struct {
	Source LogSource `json:"source"`
	Proof  Proof     `json:"proof,omitempty"`
}
type LogApply struct {
	Source LogSource `json:"source"`
	Token  string    `json:"token,omitempty"`
}
type LogRequest struct {
	LogRef
	Filter   string `json:"filter"`
	Position string `json:"position"`
}
type LogCursor struct {
	Token string `json:"token"`
	After int64  `json:"after"`
}
type LogLine struct {
	Sequence int64  `json:"sequence"`
	At       int64  `json:"at"`
	Text     string `json:"text"`
	Notice   string `json:"notice"`
}
type LogPage struct {
	Cursor LogCursor `json:"cursor"`
	Lines  []LogLine `json:"lines"`
	More   bool      `json:"more"`
	Gap    bool      `json:"gap"`
}
