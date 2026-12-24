package api

type DeployConfig struct {
	ID        string     `json:"id"`
	Revision  int64      `json:"revision"`
	ProjectID string     `json:"projectId"`
	Name      string     `json:"name"`
	Machine   ProjectUse `json:"machine"`
	Service   string     `json:"service"`
}
type TargetReview struct {
	Config DeployConfig `json:"config"`
	Proof  Proof        `json:"proof"`
}
type TargetApply struct {
	Config DeployConfig `json:"config"`
	Token  string       `json:"token"`
}
type DeployTarget struct {
	DeployConfig
	Stage             string `json:"stage"`
	Path              string `json:"path"`
	Fingerprint       string `json:"fingerprint"`
	PolicyRevision    int64  `json:"policyRevision"`
	CredentialVersion int64  `json:"credentialVersion"`
	Probe             bool   `json:"probe"`
}
type TargetPage struct {
	Targets      []DeployTarget `json:"targets"`
	CanConfigure bool           `json:"canConfigure"`
	CanDeploy    bool           `json:"canDeploy"`
	CanReconcile bool           `json:"canReconcile"`
}
type DeployInput struct {
	ProjectID  string `json:"projectId"`
	TargetID   string `json:"targetId"`
	Revision   int64  `json:"revision"`
	ArtifactID string `json:"artifactId"`
}
type DeployBaseline struct {
	Platform   string `json:"platform"`
	Slot       string `json:"slot"`
	Kind       string `json:"kind"`
	Digest     string `json:"digest"`
	Executable bool   `json:"executable"`
}
type DeployPlan struct {
	ID        string         `json:"id"`
	Input     DeployInput    `json:"input"`
	Target    DeployTarget   `json:"target"`
	Artifact  Artifact       `json:"artifact"`
	Before    DeployBaseline `json:"before"`
	Member    string         `json:"member"`
	CreatedAt int64          `json:"createdAt"`
	ExpiresAt int64          `json:"expiresAt"`
}
type DeployRef struct {
	ProjectID string `json:"projectId"`
	ID        string `json:"id"`
}
type DeployReview struct {
	Ref   DeployRef `json:"ref"`
	Proof Proof     `json:"proof"`
}
type DeployApply struct {
	Ref   DeployRef `json:"ref"`
	Token string    `json:"token"`
}
type Deployment struct {
	DeployPlan
	JobID      string         `json:"jobId"`
	ReleaseID  string         `json:"releaseId"`
	RunID      string         `json:"runId"`
	Phase      string         `json:"phase"`
	Status     string         `json:"status"`
	Reason     string         `json:"reason"`
	After      DeployBaseline `json:"after"`
	Healthy    bool           `json:"healthy"`
	FinishedAt int64          `json:"finishedAt"`
}
type DeploymentPage struct {
	Items []Deployment `json:"items"`
	More  bool         `json:"more"`
}
type DeploymentQuery struct {
	ProjectID string `json:"projectId"`
	Offset    int    `json:"offset"`
}
