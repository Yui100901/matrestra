package api

type BuildProfile struct {
	RetrySafe bool           `json:"retrySafe,omitempty"`
	Products  []BuildProduct `json:"products,omitempty"`
	ID        string         `json:"id"`
	Revision  int64          `json:"revision"`
	ProjectID string         `json:"projectId"`
	Name      string         `json:"name"`
	Script    string         `json:"script"`
	Timeout   int            `json:"timeout"`
	Machine   ProjectUse     `json:"machine"`
}
type BuildHost struct {
	User              string `json:"user"`
	Fingerprint       string `json:"fingerprint"`
	Revision          int64  `json:"revision"`
	CredentialVersion int64  `json:"credentialVersion"`
}
type BuildReview struct {
	Profile BuildProfile `json:"profile"`
	Proof   Proof        `json:"proof,omitempty"`
}
type BuildApply struct {
	RequestID string       `json:"requestId,omitempty"`
	Profile   BuildProfile `json:"profile"`
	Token     string       `json:"token,omitempty"`
}
type BuildResult struct {
	Capacity        *DeliveryCheck `json:"capacity,omitempty"`
	Artifacts       []string       `json:"artifacts,omitempty"`
	ID              string         `json:"id"`
	ProjectID       string         `json:"projectId"`
	ProfileID       string         `json:"profileId"`
	ProfileRevision int64          `json:"profileRevision"`
	NodeID          string         `json:"nodeId"`
	GraphID         string         `json:"graphId"`
	Version         int64          `json:"version"`
	RunID           string         `json:"runId"`
	Step            string         `json:"step"`
	Iteration       int            `json:"iteration"`
	Actor           string         `json:"actor"`
	Repository      string         `json:"repository"`
	InputDigest     string         `json:"inputDigest"`
	Source          string         `json:"source"`
	Status          string         `json:"status"`
	StartedAt       int64          `json:"startedAt"`
	FinishedAt      int64          `json:"finishedAt"`
	Exit            int            `json:"exit"`
	Log             string         `json:"log"`
	Output          string         `json:"output"`
}
type BuildPage struct {
	Profiles     []BuildProfile `json:"profiles"`
	Recent       []BuildResult  `json:"recent"`
	CanConfigure bool           `json:"canConfigure"`
	CanBuild     bool           `json:"canBuild"`
}
