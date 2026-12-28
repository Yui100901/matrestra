package api

// The graph pins an immutable manifest. Image IDs remain typed graph inputs
// so that build/pull steps may supply them. Values of project variables are
// never accepted as manifest literals or returned with the stored document.
type ComposeManifest struct {
	ProjectID string           `json:"projectId"`
	Name      string           `json:"name"`
	Services  []ComposeService `json:"services"`
}

type ComposeService struct {
	Name        string              `json:"name"`
	Container   string              `json:"container"`
	Depends     []ComposeDependency `json:"depends"`
	Ports       []string            `json:"ports"`
	Volumes     []string            `json:"volumes"`
	Environment []ComposeVariable   `json:"environment"`
	ReadOnly    bool                `json:"readOnly"`
	NetworkMode string              `json:"networkMode"`
}

type ComposeVariable struct {
	Name     string `json:"name"`
	Variable string `json:"variable"`
}

type ComposeDependency struct {
	Name    string `json:"name"`
	Healthy bool   `json:"healthy"`
}

type ComposeRef struct {
	ProjectID string `json:"projectId"`
	ID        string `json:"id"`
}

type ComposeRelease struct {
	ManifestID string          `json:"manifestId"`
	Previous   string          `json:"previous,omitempty"`
	Services   []ComposeStatus `json:"services"`
}

type ComposeStatus struct {
	Service     string `json:"service"`
	Name        string `json:"name"`
	ContainerID string `json:"containerId,omitempty"`
	Image       string `json:"image"`
	Health      string `json:"health,omitempty"`
}
