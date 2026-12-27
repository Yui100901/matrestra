package api

// DeviceTLSChange is accepted on an authenticated management route only.
// The private key is write-only. Apply consumes a short-lived trial token.
type DeviceTLSChange struct {
	Revision    int64  `json:"revision"`
	Action      string `json:"action,omitempty"`
	Listen      string `json:"listen,omitempty"`
	ServerName  string `json:"serverName,omitempty"`
	Certificate string `json:"certificate,omitempty"`
	PrivateKey  string `json:"privateKey,omitempty"`
	Token       string `json:"token,omitempty"`
}

type DeviceTLSEndpoint struct {
	Source      string   `json:"source"`
	Listen      string   `json:"listen,omitempty"`
	ServerName  string   `json:"serverName,omitempty"`
	Domains     []string `json:"domains,omitempty"`
	NotBefore   int64    `json:"notBefore,omitempty"`
	NotAfter    int64    `json:"notAfter,omitempty"`
	Fingerprint string   `json:"fingerprint,omitempty"`
	KeyRef      string   `json:"keyRef,omitempty"`
}

type DeviceTLSStatus struct {
	Revision  int64              `json:"revision"`
	Current   DeviceTLSEndpoint  `json:"current"`
	Previous  *DeviceTLSEndpoint `json:"previous,omitempty"`
	Candidate *DeviceTLSEndpoint `json:"candidate,omitempty"`
	Preset    bool               `json:"preset"`
	State     string             `json:"state"`
	HTTPSPath string             `json:"httpsPath,omitempty"`
	WSSPath   string             `json:"wssPath,omitempty"`
	Affected  int                `json:"affected"`
	Trial     string             `json:"trial,omitempty"`
	Token     string             `json:"token,omitempty"`
	ExpiresAt int64              `json:"expiresAt,omitempty"`
}
