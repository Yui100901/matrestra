package api

// The caller can select an observed filesystem, never a path to walk.
type SSHMountQuery struct {
	Target    SSHRef `json:"target"`
	Mount     string `json:"mount"`
	SampledAt int64  `json:"sampledAt"`
}

type SSHMountObject struct {
	Kind         string   `json:"kind"`
	Name         string   `json:"name"`
	State        string   `json:"state"`
	Bytes        *int64   `json:"bytes"`
	LogicalBytes *int64   `json:"logicalBytes,omitempty"`
	Referenced   bool     `json:"referenced,omitempty"`
	ProjectID    string   `json:"projectId,omitempty"`
	Project      string   `json:"project,omitempty"`
	Environment  string   `json:"environment,omitempty"`
	Service      string   `json:"service,omitempty"`
	BuildID      string   `json:"buildId,omitempty"`
	Deployment   string   `json:"deployment,omitempty"`
	Artifact     string   `json:"artifact,omitempty"`
	EngineID     string   `json:"engineId,omitempty"`
	SharedBy     []string `json:"sharedBy,omitempty"`
}

type SSHMountAttribution struct {
	Mount             string           `json:"mount"`
	SampledAt         int64            `json:"sampledAt"`
	ObservedAt        int64            `json:"observedAt"`
	Status            string           `json:"status"`
	UsedBytes         *int64           `json:"usedBytes"`
	AttributedBytes   *int64           `json:"attributedBytes"`
	UnattributedBytes *int64           `json:"unattributedBytes"`
	Items             []SSHMountObject `json:"items"`
	Notes             []string         `json:"notes"`
}
