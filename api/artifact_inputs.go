package api

// ArtifactInput identifies one hand-startable field on an immutable plan.
// This is a selection, not permission to run the plan.
type ArtifactInput struct {
	GraphRef
	Digest     string   `json:"digest"`
	Name       string   `json:"name"`
	Entry      string   `json:"entry"`
	EntryLabel string   `json:"entryLabel"`
	Parameter  string   `json:"parameter"`
	Label      string   `json:"label"`
	Uses       []string `json:"uses"`
}

type ArtifactInputs struct {
	Artifact Artifact        `json:"artifact"`
	Items    []ArtifactInput `json:"items"`
	Origin   string          `json:"origin,omitempty"`
}

type ArtifactStart struct {
	ArtifactRef
	Parameter string `json:"parameter"`
	Digest    string `json:"digest"`
	Plan      string `json:"plan"`
}
