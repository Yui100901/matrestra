package api

type GraphValue struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type StartGraph struct {
	GraphRef
	Service  *GraphServiceStart `json:"service,omitempty"`
	Artifact *ArtifactStart     `json:"artifact,omitempty"`
	Entry    string             `json:"entry"`
	Inputs   []GraphValue       `json:"inputs"`
	Key      string             `json:"key"`
}

type RunRef struct {
	ID string `json:"id"`
}
type GraphRun struct {
	ID          string `json:"id"`
	GraphID     string `json:"graphId"`
	Version     int64  `json:"version"`
	Entry       string `json:"entry"`
	Source      string `json:"source"`
	Parent      string `json:"parent"`
	Cause       string `json:"cause"`
	Actor       string `json:"actor"`
	Status      string `json:"status"`
	InputDigest string `json:"inputDigest"`
	StartedAt   int64  `json:"startedAt"`
	FinishedAt  int64  `json:"finishedAt"`
}

type RunStep struct {
	Node      string       `json:"node"`
	Status    string       `json:"status"`
	Selected  []int        `json:"selected"`
	Iteration int          `json:"iteration"`
	DueAt     int64        `json:"dueAt"`
	Outputs   []GraphValue `json:"outputs"`
	Reason    string       `json:"reason"`
}

type StepAttempt struct {
	RetryRunID     string `json:"retryRunId,omitempty"`
	RetryCandidate bool   `json:"retryCandidate,omitempty"`
	Checked        bool   `json:"checked,omitempty"`
	Operation      string `json:"operation"`
	Node           string `json:"node"`
	Iteration      int    `json:"iteration"`
	Generation     int64  `json:"generation"`
	Recovery       string `json:"recovery"`
	Status         string `json:"status"`
	InputDigest    string `json:"inputDigest"`
	StartedAt      int64  `json:"startedAt"`
	FinishedAt     int64  `json:"finishedAt"`
}

type RunDetail struct {
	RetryOf    *DeployRetryRef `json:"retryOf,omitempty"`
	CanAbandon bool            `json:"canAbandon,omitempty"`
	Run        GraphRun        `json:"run"`
	Steps      []RunStep       `json:"steps"`
	Attempts   []StepAttempt   `json:"attempts"`
}

// The client selects an attempt, never a graph version, target, or artifact.
type DeployRetryRef struct {
	RunID     string `json:"runId"`
	Operation string `json:"operation"`
}

type DeployRetryPreview struct {
	Batch    string     `json:"batch"`
	GraphID  string     `json:"graphId"`
	Version  int64      `json:"version"`
	Node     string     `json:"node"`
	Previous Deployment `json:"previous"`
}

type DeployRetryApply struct {
	Ref   DeployRetryRef `json:"ref"`
	Token string         `json:"token"`
}
