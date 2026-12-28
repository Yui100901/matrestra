package api

type BuildProduct struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Path string `json:"path"`
}
type Artifact struct {
	ExcludePaths      []string     `json:"excludePaths,omitempty"`
	WorkspaceArtifact string       `json:"workspaceArtifact,omitempty"`
	Environment       string       `json:"environment,omitempty"`
	ID                string       `json:"id"`
	ProjectID         string       `json:"projectId"`
	BuildID           string       `json:"buildId"`
	Product           BuildProduct `json:"product"`
	NodeID            string       `json:"nodeId"`
	GraphID           string       `json:"graphId"`
	Version           int64        `json:"version"`
	RunID             string       `json:"runId"`
	Step              string       `json:"step"`
	Repository        string       `json:"repository"`
	Pins              []RepoPin    `json:"pins"`
	InputDigest       string       `json:"inputDigest"`
	Platform          string       `json:"platform"`
	Location          string       `json:"location"`
	Digest            string       `json:"digest"`
	Bytes             int64        `json:"bytes"`
	Entries           int          `json:"entries"`
	CreatedAt         int64        `json:"createdAt"`
	Executable        bool         `json:"executable"`
}
type ArtifactCheck struct {
	ID     string `json:"id"`
	At     int64  `json:"at"`
	Actor  string `json:"actor"`
	Action string `json:"action"`
	Valid  bool   `json:"valid"`
}
type ArtifactEntry struct {
	InvalidReason string `json:"invalidReason,omitempty"`
	Valid         bool   `json:"valid"`
	Artifact
	Checks    []ArtifactCheck `json:"checks"`
	Retained  bool            `json:"retained"`
	Retention string          `json:"retention,omitempty"`
}
type ArtifactPage struct {
	Checks   []ArtifactStatus `json:"checks,omitempty"`
	Kept     []string         `json:"kept,omitempty"`
	Items    []Artifact       `json:"items"`
	CanPrune bool             `json:"canPrune"`
	More     bool             `json:"more"`
}
type ArtifactQuery struct {
	Filter    *ArtifactFilter `json:"filter,omitempty"`
	ID        string          `json:"id,omitempty"`
	ProjectID string          `json:"projectId"`
	Offset    int             `json:"offset"`
}

type ArtifactStatus struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

// Repository, ref and commit must describe the same pinned source.
type ArtifactFilter struct {
	Product      string `json:"product,omitempty"`
	Kind         string `json:"kind,omitempty"`
	Repository   string `json:"repository,omitempty"`
	Ref          string `json:"ref,omitempty"`
	Commit       string `json:"commit,omitempty"`
	SetID        string `json:"setId,omitempty"`
	Verification string `json:"verification,omitempty"`
	NodeID       string `json:"nodeId,omitempty"`
	Environment  string `json:"environment,omitempty"`
	RunID        string `json:"runId,omitempty"`
}
type ArtifactRef struct {
	ProjectID string `json:"projectId"`
	ID        string `json:"id"`
}
type ArtifactReview struct {
	Ref   ArtifactRef `json:"ref"`
	Proof Proof       `json:"proof,omitempty"`
}
type ArtifactApply struct {
	Ref   ArtifactRef `json:"ref"`
	Token string      `json:"token"`
}
