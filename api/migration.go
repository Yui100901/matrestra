package api

type JobFact struct {
	Area     string `json:"area"`
	Note     string `json:"note"`
	Mapping  string `json:"mapping"`
	Resolved bool   `json:"resolved"`
}
type JobParameter struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}
type JobInventory struct {
	Estimate   *DeliveryEstimate `json:"estimate,omitempty"`
	Name       string            `json:"name"`
	Owner      string            `json:"owner"`
	Recipe     string            `json:"recipe"`
	Parameters []JobParameter    `json:"parameters"`
	Facts      []JobFact         `json:"facts"`
}
type JobComparison struct {
	JenkinsBuild   int64        `json:"jenkinsBuild"`
	Commit         string       `json:"commit"`
	Alias          string       `json:"alias"`
	Parameters     []GraphValue `json:"parameters"`
	Digest         string       `json:"digest"`
	ArtifactID     string       `json:"artifactId"`
	DeploymentID   string       `json:"deploymentId"`
	TestsPassed    bool         `json:"testsPassed"`
	BusinessPassed bool         `json:"businessPassed"`
	Report         string       `json:"report"`
}
type HandoverCheck struct {
	Stopped  bool   `json:"stopped"`
	Drained  bool   `json:"drained"`
	Revoked  bool   `json:"revoked"`
	Verified bool   `json:"verified"`
	Version  string `json:"version"`
	Evidence string `json:"evidence"`
}
type MigrationRef struct {
	ProjectID string `json:"projectId"`
	ID        string `json:"id"`
	Revision  int64  `json:"revision"`
}
type MigrationChange struct {
	MigrationRef
	Action     string         `json:"action"`
	Inventory  *JobInventory  `json:"inventory,omitempty"`
	Comparison *JobComparison `json:"comparison,omitempty"`
	Check      *HandoverCheck `json:"check,omitempty"`
}
type MigrationReview struct {
	Change MigrationChange `json:"change"`
	Proof  Proof           `json:"proof,omitempty"`
}
type MigrationApply struct {
	RequestID string          `json:"requestId,omitempty"`
	Change    MigrationChange `json:"change"`
	Token     string          `json:"token,omitempty"`
}
type MigrationWitness struct {
	RunID         string `json:"runId"`
	GraphID       string `json:"graphId"`
	Version       int64  `json:"version"`
	InputDigest   string `json:"inputDigest"`
	Commit        string `json:"commit"`
	Digest        string `json:"digest"`
	DeploymentID  string `json:"deploymentId"`
	TargetID      string `json:"targetId"`
	DeployRunID   string `json:"deployRunId"`
	DeployGraphID string `json:"deployGraphId"`
	DeployVersion int64  `json:"deployVersion"`
}
type MigrationEvent struct {
	Revision int64  `json:"revision"`
	At       int64  `json:"at"`
	Actor    string `json:"actor"`
	Action   string `json:"action"`
	State    string `json:"state"`
	Evidence string `json:"evidence"`
	Version  string `json:"version"`
}
type JobMigration struct {
	MigrationRef
	Capacity   *DeliveryCapacity `json:"capacity,omitempty"`
	Inventory  JobInventory      `json:"inventory"`
	State      string            `json:"state"`
	Blockers   []string          `json:"blockers"`
	Comparison *JobComparison    `json:"comparison,omitempty"`
	Witness    *MigrationWitness `json:"witness,omitempty"`
	History    []MigrationEvent  `json:"history"`
}
type MigrationQuery struct {
	ProjectID string `json:"projectId"`
	Offset    int    `json:"offset"`
}
type MigrationPage struct {
	Items       []JobMigration `json:"items"`
	More        bool           `json:"more"`
	CanEdit     bool           `json:"canEdit"`
	CanHandover bool           `json:"canHandover"`
}
