package api

// RegistryConfig holds a destination and a vault reference, never secret bytes.
// An empty target ID and zero target revision identify the project default.
// An empty host removes the association. Environment-managed policies are read-only.
type RegistryConfig struct {
	Target         ContainerTarget `json:"target"`
	PolicyRevision int64           `json:"policyRevision"`
	Host           string          `json:"host"`
	PrivateIP      string          `json:"privateIp"`
	Repository     string          `json:"repository"`
	Username       string          `json:"username"`
	Credential     string          `json:"credential"`
	Version        int64           `json:"version"`
	ReadOnly       bool            `json:"readOnly"`
	Inherited      bool            `json:"inherited,omitempty"`
}

type RegistryRecipient struct {
	Target string `json:"target"`
}

type RegistryApply struct {
	Config RegistryConfig `json:"config"`
	Token  string         `json:"token"`
}

type RegistryTagQuery struct {
	Target         ContainerTarget `json:"target"`
	PolicyRevision int64           `json:"policyRevision"`
	After          string          `json:"after"`
}

type RegistryTags struct {
	Tags []string `json:"tags"`
	Next string   `json:"next"`
}
