package api

// Device is a safe operational projection. Public keys, session references
// and one-time registration credentials have no place in the list.
type Device struct {
	AgentDiagnostics bool   `json:"agentDiagnostics,omitempty"`
	AgentMetrics     bool   `json:"agentMetrics,omitempty"`
	NodeAgent        bool   `json:"nodeAgent,omitempty"`
	AgentLastSeen    int64  `json:"agentLastSeen,omitempty"`
	ChannelReady     bool   `json:"channelReady"`
	Delivery         string `json:"delivery"`
	DeliveryAt       int64  `json:"deliveryAt"`
	Channel          string `json:"channel"`
	DetachedAt       int64  `json:"detachedAt"`
	Node             Node   `json:"node"`
	ID               string `json:"id"`
	Revision         int64  `json:"revision"`
	KeyVersion       int64  `json:"keyVersion"`
	Generation       int64  `json:"generation"`
	State            string `json:"state"`
	KeyHint          string `json:"keyHint"`
	Manual           bool   `json:"manual"`
	ExpiresAt        int64  `json:"expiresAt"`
	LastSeen         int64  `json:"lastSeen"`
	IdleUntil        int64  `json:"idleUntil"`
	Online           bool   `json:"online"`
	Reason           string `json:"reason"`
	LastDenial       string `json:"lastDenial"`
	DeniedAt         int64  `json:"deniedAt"`
}
type DeviceChange struct {
	NodeID       string `json:"nodeId"`
	NodeRevision int64  `json:"nodeRevision"`
	Revision     int64  `json:"revision"`
	Action       string `json:"action"`
	PublicKey    string `json:"publicKey"`
	Minutes      int    `json:"minutes"`
	Manual       bool   `json:"manual"`
}
type DeviceImpact struct {
	Current      Device `json:"current"`
	State        string `json:"state"`
	KeyHint      string `json:"keyHint"`
	DropsSession bool   `json:"dropsSession"`
}
type DeviceReview struct {
	Change DeviceChange `json:"change"`
	Proof  Proof        `json:"proof,omitempty"`
}
type ApplyDevice struct {
	Change DeviceChange `json:"change"`
	Token  string       `json:"token"`
}
type DeviceResult struct {
	Device Device `json:"device"`
	Code   string `json:"code,omitempty"`
}
