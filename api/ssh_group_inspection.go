package api

type SSHGroupInspectionRequest struct {
	Action                  string                `json:"action"`
	GroupID                 string                `json:"groupId"`
	GroupRevision           int64                 `json:"groupRevision"`
	ExpectedVersion         int64                 `json:"expectedVersion,omitempty"`
	ExpectedIntervalMinutes int                   `json:"expectedIntervalMinutes,omitempty"`
	IntervalMinutes         int                   `json:"intervalMinutes,omitempty"`
	ReferenceID             string                `json:"referenceId,omitempty"`
	ReportID                string                `json:"reportId,omitempty"`
	Fields                  []string              `json:"fields,omitempty"`
	Targets                 []SSHInspectionTarget `json:"targets,omitempty"`
}

type SSHGroupBaseline struct {
	Version     int64           `json:"version"`
	ReferenceID string          `json:"referenceId"`
	ReportID    string          `json:"reportId"`
	Fields      []string        `json:"fields"`
	ConfirmedAt int64           `json:"confirmedAt"`
	Sample      SSHServerSample `json:"sample"`
}

type SSHGroupObservation struct {
	ServerID   string           `json:"serverId"`
	Collection SSHCollection    `json:"collection"`
	Sample     *SSHServerSample `json:"sample,omitempty"`
}

type SSHGroupReport struct {
	ID        string                `json:"id"`
	Version   int64                 `json:"version"`
	CreatedAt int64                 `json:"createdAt"`
	Scheduled bool                  `json:"scheduled"`
	Items     []SSHGroupObservation `json:"items"`
}

type SSHGroupInspection struct {
	GroupID         string             `json:"groupId"`
	GroupRevision   int64              `json:"groupRevision"`
	Version         int64              `json:"version"`
	CanManage       bool               `json:"canManage"`
	Stale           bool               `json:"stale"`
	IntervalMinutes int                `json:"intervalMinutes"`
	NextAt          int64              `json:"nextAt,omitempty"`
	Baselines       []SSHGroupBaseline `json:"baselines"`
	Reports         []SSHGroupReport   `json:"reports"`
}
