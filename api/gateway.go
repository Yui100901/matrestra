package api

// GatewayPage includes deployment presets and the active overrides in the
// caller's space. Trust references never expose certificates or private keys.
type GatewayPage struct {
	Items  []ActionGateway `json:"items"`
	Trusts []GatewayTrust  `json:"trusts"`
}

type ActionGateway struct {
	Address     string `json:"address"`
	Protocol    string `json:"protocol"`
	Source      string `json:"source"`
	Revision    int64  `json:"revision"`
	Enabled     bool   `json:"enabled"`
	Preset      bool   `json:"preset"`
	TrustID     string `json:"trustId"`
	ClientUntil int64  `json:"clientUntil"`
	CAUntil     int64  `json:"caUntil"`
	UpdatedAt   int64  `json:"updatedAt"`
}

type GatewayTrust struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"`
	ClientUntil int64  `json:"clientUntil"`
	CAUntil     int64  `json:"caUntil"`
}

type GatewayChange struct {
	Action      string `json:"action"`
	Address     string `json:"address"`
	Protocol    string `json:"protocol"`
	Revision    int64  `json:"revision"`
	TrustID     string `json:"trustId,omitempty"`
	Name        string `json:"name,omitempty"`
	CA          string `json:"ca,omitempty"`
	Certificate string `json:"certificate,omitempty"`
	PrivateKey  string `json:"privateKey,omitempty"`
}

type GatewayResult struct {
	Gateway   ActionGateway `json:"gateway"`
	PeerUntil int64         `json:"peerUntil"`
	Failure   string        `json:"failure,omitempty"`
}
