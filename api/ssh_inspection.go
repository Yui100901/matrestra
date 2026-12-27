package api

type SSHInspectionTarget struct {
	Target      SSHRef `json:"target"`
	Revision    int64  `json:"revision"`
	AttemptedAt int64  `json:"attemptedAt,omitempty"`
	SnapshotID  string `json:"snapshotId,omitempty"`
}

type SSHInspectionRequest struct {
	Action        string                `json:"action"`
	Targets       []SSHInspectionTarget `json:"targets"`
	StartsAt      int64                 `json:"startsAt,omitempty"`
	EndsAt        int64                 `json:"endsAt,omitempty"`
	Reason        string                `json:"reason,omitempty"`
	IntervalHours int                   `json:"intervalHours,omitempty"`
}

type SSHInspectionResult struct {
	ID    string `json:"id"`
	Count int    `json:"count"`
}

type SSHMaintenance struct {
	ID       string `json:"id"`
	StartsAt int64  `json:"startsAt"`
	EndsAt   int64  `json:"endsAt"`
	Reason   string `json:"reason"`
	EndedAt  int64  `json:"endedAt,omitempty"`
}

type SSHInspectionSnapshot struct {
	ID         string           `json:"id"`
	CreatedAt  int64            `json:"createdAt"`
	Scheduled  bool             `json:"scheduled"`
	Collection SSHCollection    `json:"collection"`
	Sample     *SSHServerSample `json:"sample,omitempty"`
	BaselineID string           `json:"baselineId,omitempty"`
	Baseline   *SSHServerSample `json:"baseline,omitempty"`
}

type SSHInspections struct {
	Revision      int64                   `json:"revision"`
	IntervalHours int                     `json:"intervalHours"`
	NextAt        int64                   `json:"nextAt,omitempty"`
	Baseline      *SSHInspectionSnapshot  `json:"baseline,omitempty"`
	Maintenance   *SSHMaintenance         `json:"maintenance,omitempty"`
	History       []SSHInspectionSnapshot `json:"history"`
}
