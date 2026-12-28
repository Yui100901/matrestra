package api

// DeliverySettings is scoped to the authenticated space. The server alone
// resolves SSH identity and policy revision. No credential data is accepted.
type DeliverySettings struct {
	CanManage bool             `json:"canManage"`
	Revision  int64            `json:"revision"`
	Sources   []DeliverySource `json:"sources"`
	Hosts     []DeliveryHost   `json:"hosts"`
}

type DeliverySource struct {
	Address     string `json:"address,omitempty"`
	ProjectID   string `json:"projectId,omitempty"`
	Algorithm   string `json:"algorithm,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Username    string `json:"username"`
	Repository  string `json:"repository"`
	ID          int64  `json:"id"`
	Managed     bool   `json:"managed"`
}

type DeliveryHost struct {
	NodeID      string `json:"nodeId"`
	User        string `json:"user"`
	Fingerprint string `json:"fingerprint"`
	Build       bool   `json:"build"`
	Deploy      bool   `json:"deploy"`
	Root        string `json:"root"`
	Stage       string `json:"stage"`
	Probe       string `json:"probe"`
	Managed     bool   `json:"managed"`
}

type DeliverySourceInput struct {
	Address     string `json:"address,omitempty"`
	ProjectID   string `json:"projectId,omitempty"`
	Algorithm   string `json:"algorithm,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Observation string `json:"observation,omitempty"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Username    string `json:"username,omitempty"`
	ID          int64  `json:"id,omitempty"`
}

type DeliveryHostInput struct {
	NodeID string `json:"nodeId"`
	Build  bool   `json:"build"`
	Deploy bool   `json:"deploy"`
	Root   string `json:"root,omitempty"`
	Stage  string `json:"stage,omitempty"`
	Probe  string `json:"probe,omitempty"`
}

type DeliverySettingsQuery struct {
	ProjectID string `json:"projectId,omitempty"`
}

type DeliverySettingsChange struct {
	Revision int64                `json:"revision"`
	Source   *DeliverySourceInput `json:"source,omitempty"`
	Host     *DeliveryHostInput   `json:"host,omitempty"`
	Remove   bool                 `json:"remove,omitempty"`
}
