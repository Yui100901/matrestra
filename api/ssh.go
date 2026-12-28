package api

type SSHIdentity struct {
	Algorithm   string `json:"algorithm"`
	Fingerprint string `json:"fingerprint"`
}
type SSHConfig struct {
	EndpointID   string `json:"endpointId"`
	User         string `json:"user"`
	Method       string `json:"method"`
	CredentialID string `json:"credentialId"`
	Version      int64  `json:"version"`
}
type SSHRef struct {
	NodeID       string `json:"nodeId"`
	NodeRevision int64  `json:"nodeRevision"`
	Revision     int64  `json:"revision"`
}
type SSHBinding struct {
	SSHRef
	SSHConfig
	Address  string      `json:"address"`
	Observed SSHIdentity `json:"observed"`
	Trusted  SSHIdentity `json:"trusted"`
	State    string      `json:"state"`
}
type SSHVerification struct {
	At       int64       `json:"at"`
	Actor    string      `json:"actor"`
	Event    string      `json:"event"`
	Identity SSHIdentity `json:"identity"`
	Prior    SSHIdentity `json:"prior"`
	Revision int64       `json:"revision"`
}
type SSHProbeRecord struct {
	At        int64        `json:"at"`
	Status    string       `json:"status"`
	SampledAt int64        `json:"sampledAt,omitempty"`
	Usage     *ServerUsage `json:"usage,omitempty"`
}
type SSHDetail struct {
	Probes          []SSHProbeRecord  `json:"probes"`
	Collection      *SSHCollection    `json:"collection,omitempty"`
	Sample          *SSHServerSample  `json:"sample,omitempty"`
	StaleCredential bool              `json:"staleCredential,omitempty"`
	ReferenceReady  bool              `json:"referenceReady,omitempty"`
	ProbeStatus     string            `json:"probeStatus,omitempty"`
	ProbedAt        int64             `json:"probedAt,omitempty"`
	Actions         []string          `json:"actions"`
	Binding         SSHBinding        `json:"binding"`
	History         []SSHVerification `json:"history"`
}
type SSHStatus struct {
	Login         string         `json:"login,omitempty"`
	Address       string         `json:"address,omitempty"`
	ProbeRevision int64          `json:"probeRevision,omitempty"`
	Monitor       string         `json:"monitor,omitempty"`
	Interface     string         `json:"interface,omitempty"`
	RX            *float64       `json:"rx,omitempty"`
	TX            *float64       `json:"tx,omitempty"`
	RootDisk      *float64       `json:"rootDisk,omitempty"`
	Usage         *ServerUsage   `json:"usage,omitempty"`
	Collection    *SSHCollection `json:"collection,omitempty"`
	NodeID        string         `json:"nodeId"`
	NodeRevision  int64          `json:"nodeRevision"`
	State         string         `json:"state"`
	ProbeStatus   string         `json:"probeStatus,omitempty"`
	ProbedAt      int64          `json:"probedAt,omitempty"`
}
type SSHChange struct {
	SSHRef
	Action   string      `json:"action"`
	Config   SSHConfig   `json:"config"`
	Identity SSHIdentity `json:"identity"`
}
type SSHReview struct {
	Change SSHChange `json:"change"`
	Proof  Proof     `json:"proof,omitempty"`
}
type SSHApply struct {
	Change SSHChange `json:"change"`
	Token  string    `json:"token"`
}
type SSHResult struct {
	Status  string     `json:"status"`
	Binding SSHBinding `json:"binding"`
}

// A failed attempt keeps the previous sample and its original expiry.
type SSHCollection struct {
	Status      string `json:"status"`
	AttemptedAt int64  `json:"attemptedAt"`
	SampledAt   int64  `json:"sampledAt,omitempty"`
	ExpiresAt   int64  `json:"expiresAt,omitempty"`
}

type SSHServerSample struct {
	SwapBytes      *int64    `json:"swapBytes,omitempty"`
	Cgroup         string    `json:"cgroup,omitempty"`
	Docker         string    `json:"docker,omitempty"`
	Compose        string    `json:"compose,omitempty"`
	System         string    `json:"system,omitempty"`
	Kernel         string    `json:"kernel,omitempty"`
	Arch           string    `json:"arch,omitempty"`
	UptimeSeconds  *int64    `json:"uptimeSeconds,omitempty"`
	CPUModel       string    `json:"cpuModel,omitempty"`
	CPUs           *int      `json:"cpus,omitempty"`
	CPUPercent     *float64  `json:"cpuPercent,omitempty"`
	Load           []float64 `json:"load"`
	MemoryBytes    *int64    `json:"memoryBytes,omitempty"`
	AvailableBytes *int64    `json:"availableBytes,omitempty"`
	Disks          []SSHDisk `json:"disks"`
	Unavailable    []string  `json:"unavailable"`
}

type SSHDisk struct {
	Mount          string `json:"mount"`
	TotalBytes     int64  `json:"totalBytes"`
	UsedBytes      int64  `json:"usedBytes"`
	AvailableBytes int64  `json:"availableBytes"`
}
