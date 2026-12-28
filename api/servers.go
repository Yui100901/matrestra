package api

// Server reuses the underlying object ID and revision for SSH, grants,
// groups and project selection. Editing notes must not expire a trusted key.
type Server struct {
	Node
	Endpoints []NodeEndpoint `json:"endpoints"`
	Profile   ServerProfile  `json:"profile"`
}

type ServerProfile struct {
	Revision    int64    `json:"revision"`
	Tags        []string `json:"tags"`
	Description string   `json:"description"`
}

type SaveServer struct {
	SaveNode
	Profile ServerProfile `json:"profile"`
}

// Project only the usage needed on the list. Full filesystem paths,
// kernel information and individual samples stay on the server detail.
type ServerUsage struct {
	CPU    *float64 `json:"cpu,omitempty"`
	Memory *float64 `json:"memory,omitempty"`
	Disk   *float64 `json:"disk,omitempty"`
}
