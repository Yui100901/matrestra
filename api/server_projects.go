package api

// Exactly one source must be pinned. Group membership and project links
// are always resolved on the server, including when a user changes page.
type ServerProjectQuery struct {
	ServerID string `json:"serverId,omitempty"`
	GroupID  string `json:"groupId,omitempty"`
	Revision int64  `json:"revision"`
	Offset   int    `json:"offset"`
	Keyword  string `json:"keyword,omitempty"`
}

// These are historical, registered release images. No container inventory
// is fetched when a user opens this read-only directory.
type ServerReleaseImage struct {
	Stack   string `json:"stack,omitempty"`
	Service string `json:"service,omitempty"`
	Name    string `json:"name"`
	Digest  string `json:"digest"`
}

type ServerServiceRelease struct {
	ServiceRelease
	LastFailure *DeliveryActivity    `json:"lastFailure,omitempty"`
	Service     string               `json:"service"`
	Name        string               `json:"name"`
	TargetName  string               `json:"targetName"`
	Images      []ServerReleaseImage `json:"images,omitempty"`
}

type ServerProject struct {
	ProjectID     string                 `json:"projectId"`
	Project       string                 `json:"project"`
	EnvironmentID string                 `json:"environmentId"`
	Environment   string                 `json:"environment"`
	ServerID      string                 `json:"serverId"`
	Server        string                 `json:"server"`
	Services      []ServerServiceRelease `json:"services,omitempty"`
}

type ServerProjectPage struct {
	Items []ServerProject `json:"items"`
	More  bool            `json:"more"`
}
