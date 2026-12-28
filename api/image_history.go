package api

type ImageHistoryQuery struct {
	Target ContainerTarget `json:"target"`
	Image  string          `json:"image"`
	Offset int             `json:"offset"`
}

// Do not expose daemon build commands, comments or environment values.
type ImageLayerHistory struct {
	ID        string `json:"id,omitempty"`
	CreatedAt int64  `json:"createdAt,omitempty"`
	Bytes     *int64 `json:"bytes,omitempty"`
}
type ImageHistory struct {
	Layers []ImageLayerHistory `json:"layers"`
	More   bool                `json:"more"`
}
type ImageBuildOrigin struct {
	OperationID string   `json:"operationId"`
	ArtifactID  string   `json:"artifactId"`
	Digest      string   `json:"digest"`
	Host        string   `json:"host"`
	Platform    string   `json:"platform"`
	Graph       GraphRef `json:"graph"`
	RunID       string   `json:"runId"`
	CreatedAt   int64    `json:"createdAt"`
}
type ImageBuildOrigins struct {
	Items []ImageBuildOrigin `json:"items"`
	More  bool               `json:"more"`
}
