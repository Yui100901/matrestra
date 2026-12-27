package api

// A feature is scoped to its owning product, keyed and versioned. SeatMode
// must explicitly select "binding" or "seat" for commercial access.
type ProductFeature struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Capability  int64  `json:"capability"`
	Access      string `json:"access"`
	Entitlement string `json:"entitlement"`
	SeatMode    string `json:"seatMode"`
	Local       bool   `json:"local"`
	HighRisk    bool   `json:"highRisk"`
}
type Product struct {
	ID       string           `json:"id"`
	Revision int64            `json:"revision"`
	Name     string           `json:"name"`
	State    string           `json:"state"`
	Minimum  string           `json:"minimum"`
	Grace    bool             `json:"grace"`
	Features []ProductFeature `json:"features"`
	// List-only summaries use publication order, never version label order.
	LatestPublished     string `json:"latestPublished,omitempty"`
	ActiveInstallations int    `json:"activeInstallations,omitempty"`
}
type ProductRef struct {
	ID string `json:"id"`
}
type Release struct {
	ID          string `json:"id"`
	ProductID   string `json:"productId"`
	Label       string `json:"label"`
	State       string `json:"state"`
	ScheduledAt int64  `json:"scheduledAt"`
	PublishedAt int64  `json:"publishedAt"`
	Order       int64  `json:"order"`
}
type Installation struct {
	ID        string `json:"id"`
	ProductID string `json:"productId"`
	ReleaseID string `json:"releaseId"`
	DeviceID  string `json:"deviceId"`
	NodeID    string `json:"nodeId"`
	Revision  int64  `json:"revision"`
	State     string `json:"state"`
}
type ProductDetail struct {
	Product       Product        `json:"product"`
	Releases      []Release      `json:"releases"`
	Installations []Installation `json:"installations"`
}
type ProductChange struct {
	ID             string           `json:"id"`
	Revision       int64            `json:"revision"`
	Action         string           `json:"action"`
	Name           string           `json:"name,omitempty"`
	ReleaseID      string           `json:"releaseId,omitempty"`
	Label          string           `json:"label,omitempty"`
	ScheduledAt    int64            `json:"scheduledAt,omitempty"`
	Features       []ProductFeature `json:"features"`
	Grace          bool             `json:"grace,omitempty"`
	DeviceID       string           `json:"deviceId,omitempty"`
	InstallationID string           `json:"installationId,omitempty"`
}
type ProductImpact struct {
	DeviceName         string   `json:"deviceName,omitempty"`
	DeviceNodeRevision int64    `json:"deviceNodeRevision,omitempty"`
	Restored           []string `json:"restored,omitempty"`
	RequiresProof      bool     `json:"requiresProof"`
	Current            *Product `json:"current"`
	Affected           []string `json:"affected"`
	DeviceRevision     int64    `json:"deviceRevision"`
	NextRevision       int64    `json:"nextRevision"`
}
type ProductReview struct {
	Change ProductChange `json:"change"`
	Proof  Proof         `json:"proof,omitempty"`
}
type ApplyProduct struct {
	Change ProductChange `json:"change"`
	Token  string        `json:"token"`
}
