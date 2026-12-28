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
