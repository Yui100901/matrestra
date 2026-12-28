package api

// SceneRole has no IAM meaning. Revision pins the node, including its type
// version and endpoint set, independently of the group revision.
type NodePlacement struct {
	ID        string `json:"id"`
	Revision  int64  `json:"revision"`
	SceneRole string `json:"sceneRole"`
}
type NodeGroup struct {
	Description *string         `json:"description,omitempty"`
	Servers     bool            `json:"servers,omitempty"`
	ID          string          `json:"id"`
	Revision    int64           `json:"revision"`
	Name        string          `json:"name"`
	Members     []NodePlacement `json:"members"`
	Retired     bool            `json:"retired"`
}
type NodeGroupImpact struct {
	RequiresConfirmation bool       `json:"requiresConfirmation"`
	Current              *NodeGroup `json:"current"`
	Next                 NodeGroup  `json:"next"`
	Added                []string   `json:"added"`
	Removed              []string   `json:"removed"`
	Reassigned           []string   `json:"reassigned"`
	HighRisk             []string   `json:"highRisk"`
}
type NodeGroupReview struct {
	RequestID string    `json:"requestId,omitempty"`
	Group     NodeGroup `json:"group"`
	Proof     Proof     `json:"proof,omitempty"`
}
type SaveNodeGroup struct {
	RequestID string    `json:"requestId,omitempty"`
	Group     NodeGroup `json:"group"`
	Token     string    `json:"token"`
}
type FrozenGroup struct {
	ID         string    `json:"id"`
	Group      NodeGroup `json:"group"`
	HighRisk   []string  `json:"highRisk"`
	CreatedAt  int64     `json:"createdAt"`
	Mine       bool      `json:"mine"`
	ApprovedAt int64     `json:"approvedAt"`
}
type FreezeRef struct {
	ID string `json:"id"`
}
type FreezeReview struct {
	ID    string `json:"id"`
	Proof Proof  `json:"proof"`
}
type ApproveGroup struct {
	ID    string `json:"id"`
	Token string `json:"token"`
}
