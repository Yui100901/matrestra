package api

// A check accepts only a registered target revision. Host, service path,
// credentials and deployment slots are always resolved on the server.
type ServiceVersionTarget struct {
	ProjectID string `json:"projectId"`
	TargetID  string `json:"targetId"`
	Revision  int64  `json:"revision"`
}

type ServiceVersionResult struct {
	CheckedAt  int64           `json:"checkedAt"`
	State      string          `json:"state"`
	Platform   string          `json:"platform"`
	Expected   *DeployBaseline `json:"expected,omitempty"`
	Actual     *DeployBaseline `json:"actual,omitempty"`
	DeployedAt int64           `json:"deployedAt,omitempty"`
	ArtifactID string          `json:"artifactId,omitempty"`
	Healthy    bool            `json:"healthy"`
}

type VersionScope struct {
	ProjectID   string `json:"projectId"`
	Service     string `json:"service"`
	Environment string `json:"environment"`
}

type VersionSelection struct {
	TargetID string `json:"targetId"`
	ServerID string `json:"serverId"`
	Revision int64  `json:"revision"`
}

type ServiceVersionBatch struct {
	VersionScope
	Targets []VersionSelection `json:"targets"`
}

type VersionReportQuery struct {
	VersionScope
	TargetID string `json:"targetId,omitempty"`
	Offset   int    `json:"offset"`
}

type VersionReportRef struct {
	VersionScope
	TargetID string `json:"targetId,omitempty"`
	ID       string `json:"id"`
}

type VersionCounts struct {
	Match       int `json:"match"`
	Different   int `json:"different"`
	Empty       int `json:"empty"`
	Unknown     int `json:"unknown"`
	Unreachable int `json:"unreachable"`
	Stale       int `json:"stale"`
}

type VersionReportSummary struct {
	VersionReportRef
	StartedAt  int64         `json:"startedAt"`
	FinishedAt int64         `json:"finishedAt"`
	Counts     VersionCounts `json:"counts"`
	Mixed      bool          `json:"mixed"`
}

type VersionReportPage struct {
	Items []VersionReportSummary `json:"items"`
	More  bool                   `json:"more"`
}

type VersionObservation struct {
	CheckedAt int64          `json:"checkedAt"`
	Actual    DeployBaseline `json:"actual"`
}

type VersionImageObservation struct {
	CheckedAt int64  `json:"checkedAt"`
	Actual    string `json:"actual"`
}

// Expected comes from a managed deployment. Only the current inventory
// may populate Actual. Container arguments and configuration are excluded.
type VersionImage struct {
	Platform  string                   `json:"platform"`
	Previous  *VersionImageObservation `json:"previous,omitempty"`
	Operation string                   `json:"operation"`
	Stack     string                   `json:"stack,omitempty"`
	Service   string                   `json:"service,omitempty"`
	Name      string                   `json:"name"`
	Expected  string                   `json:"expected"`
	Actual    string                   `json:"actual,omitempty"`
	State     string                   `json:"state"`
	CheckedAt int64                    `json:"checkedAt"`
}

// A report contains only authorized release identifiers and measured
// digests. Historical observations are never substituted for a live read.
type VersionReportRow struct {
	VersionSelection
	Images   []VersionImage       `json:"images,omitempty"`
	State    string               `json:"state"`
	File     ServiceVersionResult `json:"file"`
	Previous *VersionObservation  `json:"previous,omitempty"`
}

type ServiceVersionReport struct {
	VersionReportSummary
	Rows      []VersionReportRow `json:"rows"`
	CanRemove bool               `json:"canRemove"`
}
