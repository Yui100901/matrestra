package api

type ImageProductQuery struct {
	ProjectID string `json:"projectId"`
	Name      string `json:"name,omitempty"`
	ID        string `json:"id,omitempty"`
	Offset    int    `json:"offset"`
}

// ImageRegistration pins successful operations on the same host and graph
// run. A registry tag alone cannot identify the optional registry copy.
type ImageRegistration struct {
	Revision int64  `json:"revision"`
	BuiltBy  string `json:"builtBy"`
	PushedBy string `json:"pushedBy,omitempty"`
}

type ImageProductVersion struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Registration ImageRegistration `json:"registration"`
	Host         ContainerHost     `json:"host"`
	Graph        GraphRef          `json:"graph"`
	RunID        string            `json:"runId"`
	Image        string            `json:"image"`
	Manifest     string            `json:"manifest,omitempty"`
	CreatedAt    int64             `json:"createdAt"`
	Bytes        int64             `json:"bytes"`
}

type ImageProductPage struct {
	Items []ImageProductVersion `json:"items"`
	More  bool                  `json:"more"`
}
