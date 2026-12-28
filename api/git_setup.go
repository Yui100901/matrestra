package api

// GitObserve is the only request allowed to connect to a new SSH endpoint.
// It gathers the host key without authenticating or selecting a credential.
type GitObserve struct {
	ProjectID string `json:"projectId"`
	Name      string `json:"name"`
	URL       string `json:"url"`
	Revision  int64  `json:"revision"`
}

type GitObservation struct {
	Address     string `json:"address"`
	Algorithm   string `json:"algorithm"`
	Fingerprint string `json:"fingerprint"`
	Ticket      Ticket `json:"ticket"`
}

// GitConnect tests an admitted origin before the project repository is saved.
// It can list refs but never request files, arbitrary URLs or raw credentials.
type GitConnect struct {
	ProjectID    string `json:"projectId"`
	Origin       string `json:"origin"`
	CredentialID string `json:"credentialId,omitempty"`
	Version      int64  `json:"version,omitempty"`
	Query        string `json:"query,omitempty"`
	RefType      string `json:"refType,omitempty"`
	Offset       int    `json:"offset,omitempty"`
}
