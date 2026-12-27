package api

// MQTTEndpoint deliberately excludes the certificate data and password.
type MQTTEndpoint struct {
	Source      string `json:"source"`
	URL         string `json:"url,omitempty"`
	Username    string `json:"username,omitempty"`
	PasswordRef string `json:"passwordRef,omitempty"`
	CustomCA    bool   `json:"customCA"`
}

type MQTTStatus struct {
	Revision    int64         `json:"revision"`
	CanManage   bool          `json:"canManage"`
	State       string        `json:"state"`
	Current     MQTTEndpoint  `json:"current"`
	Previous    *MQTTEndpoint `json:"previous,omitempty"`
	Preset      bool          `json:"preset"`
	ConnectedAt int64         `json:"connectedAt,omitempty"`
	ReceivedAt  int64         `json:"receivedAt,omitempty"`
	SentAt      int64         `json:"sentAt,omitempty"`
	Retries     int           `json:"retries"`
	Affected    int           `json:"affected"`
	Trial       string        `json:"trial,omitempty"`
	Candidate   *MQTTEndpoint `json:"candidate,omitempty"`
	Token       string        `json:"token,omitempty"`
	ExpiresAt   int64         `json:"expiresAt,omitempty"`
}

type MQTTChange struct {
	Revision int64  `json:"revision"`
	Action   string `json:"action,omitempty"`
	URL      string `json:"url,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	CA       string `json:"ca,omitempty"`
	Token    string `json:"token,omitempty"`
}
