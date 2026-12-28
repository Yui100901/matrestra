package api

// BuildAliases are assigned by the server and retained across revisions.
// Older snapshots have no map and use their first two names.
type BuildAliases struct {
	Artifact  string `json:"artifact,omitempty"`
	Secondary string `json:"secondary,omitempty"`
}

type BuildProductQuery struct {
	Profiles []string `json:"profiles"`
}
type BuildProductSet struct {
	Profile  string         `json:"profile"`
	Aliases  BuildAliases   `json:"aliases"`
	Products []BuildProduct `json:"products"`
}

type BuildProfile struct {
	ExcludePaths []string       `json:"excludePaths,omitempty"`
	Aliases      *BuildAliases  `json:"aliases,omitempty"`
	RetrySafe    bool           `json:"retrySafe,omitempty"`
	Products     []BuildProduct `json:"products,omitempty"`
	ID           string         `json:"id"`
	Revision     int64          `json:"revision"`
	ProjectID    string         `json:"projectId"`
	Name         string         `json:"name"`
	Script       string         `json:"script"`
	Timeout      int            `json:"timeout"`
	Machine      ProjectUse     `json:"machine"`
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
type ProductProgress struct {
	Received  int64  `json:"received"`
	Completed int    `json:"completed"`
	Total     int    `json:"total"`
	Product   string `json:"product"`
}
type BuildResult struct {
	WorkspaceArtifact string           `json:"workspaceArtifact,omitempty"`
	ProductNames      []string         `json:"productNames,omitempty"`
	Aliases           *BuildAliases    `json:"aliases,omitempty"`
	Progress          *ProductProgress `json:"progress,omitempty"`
	Failure           string           `json:"failure,omitempty"`
	Capacity          *DeliveryCheck   `json:"capacity,omitempty"`
	Artifacts         []string         `json:"artifacts,omitempty"`
	ID                string           `json:"id"`
	ProjectID         string           `json:"projectId"`
	ProfileID         string           `json:"profileId"`
	ProfileRevision   int64            `json:"profileRevision"`
	NodeID            string           `json:"nodeId"`
	GraphID           string           `json:"graphId"`
	Version           int64            `json:"version"`
	RunID             string           `json:"runId"`
	Step              string           `json:"step"`
	Iteration         int              `json:"iteration"`
	Actor             string           `json:"actor"`
	Repository        string           `json:"repository"`
	InputDigest       string           `json:"inputDigest"`
	Source            string           `json:"source"`
	Status            string           `json:"status"`
	StartedAt         int64            `json:"startedAt"`
	FinishedAt        int64            `json:"finishedAt"`
	Exit              int              `json:"exit"`
	Log               string           `json:"log"`
	Output            string           `json:"output"`
}
type BuildPage struct {
	Profiles     []BuildProfile `json:"profiles"`
	Recent       []BuildResult  `json:"recent"`
	CanConfigure bool           `json:"canConfigure"`
	CanBuild     bool           `json:"canBuild"`
}
