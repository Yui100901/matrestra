package api

// ResourceQuery is sent in the body. A blank kind includes every installed
// provider for which the current subject has a readable object.
type ResourceQuery struct {
	Keyword string `json:"keyword"`
	Kind    string `json:"kind"`
	Offset  int    `json:"offset"`
	Limit   int    `json:"limit"`
}

// A ResourceHit is a typed reference, never an arbitrary URL or permission.
// ParentID is the owning object when a detail needs both keys. Catalog marks
// a hit visible through the directory only. Resolve every reference afresh.
type ResourceHit struct {
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	ParentID string `json:"parentId,omitempty"`
	TargetID string `json:"targetId,omitempty"`
	Parent   string `json:"parent,omitempty"`
	Status   string `json:"status,omitempty"`
	Catalog  bool   `json:"catalog,omitempty"`
}

type ResourceResults struct {
	Items   []ResourceHit `json:"items"`
	Total   int           `json:"total"`
	Partial bool          `json:"partial"`
}
