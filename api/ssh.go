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
type SSHDetail struct {
	StaleCredential bool              `json:"staleCredential,omitempty"`
	ReferenceReady  bool              `json:"referenceReady,omitempty"`
	ProbeStatus     string            `json:"probeStatus,omitempty"`
	ProbedAt        int64             `json:"probedAt,omitempty"`
	Actions         []string          `json:"actions"`
	Binding         SSHBinding        `json:"binding"`
	History         []SSHVerification `json:"history"`
}
type SSHStatus struct {
	NodeID       string `json:"nodeId"`
	NodeRevision int64  `json:"nodeRevision"`
	State        string `json:"state"`
	ProbeStatus  string `json:"probeStatus,omitempty"`
	ProbedAt     int64  `json:"probedAt,omitempty"`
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
