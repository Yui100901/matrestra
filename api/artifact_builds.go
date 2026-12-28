package api

// A run may produce files from several build steps. Only public identity and
// the requested product metadata cross the build picker boundary.
type ArtifactBuildQuery struct {
	ProjectID string         `json:"projectId"`
	Products  []BuildProduct `json:"products"`
	Search    string         `json:"search,omitempty"`
	Before    string         `json:"before,omitempty"`
	RunID     string         `json:"runId,omitempty"`
}
type ArtifactBuild struct {
	RunID     string `json:"runId"`
	Name      string `json:"name"`
	CreatedAt int64  `json:"createdAt"`
	Version   int64  `json:"version"`
}
type ArtifactBuildPage struct {
	Items     []ArtifactBuild `json:"items"`
	Artifacts []Artifact      `json:"artifacts,omitempty"`
	More      bool            `json:"more"`
}
