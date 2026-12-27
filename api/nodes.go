package api

// Field constraints are explicit on the wire. A zero bound differs from
// an absent bound. Only string fields can declare an enumeration.
type FieldSpec struct {
	Key       string   `json:"key"`
	Type      string   `json:"type"`
	Required  bool     `json:"required"`
	Unit      string   `json:"unit"`
	Minimum   *float64 `json:"minimum,omitempty"`
	Maximum   *float64 `json:"maximum,omitempty"`
	MaxLength int      `json:"maxLength"`
	Choices   []string `json:"choices,omitempty"`
	// Report policies are valid only on top-level properties. Older schemas
	// omit them and retain the free, 120 second defaults.
	FreshSeconds int64  `json:"freshSeconds,omitempty"`
	Access       string `json:"access,omitempty"`
}
type EventSpec struct {
	Key          string      `json:"key"`
	Fields       []FieldSpec `json:"fields"`
	FreshSeconds int64       `json:"freshSeconds,omitempty"`
	Access       string      `json:"access,omitempty"`
}
type ActionSpec struct {
	RetrySafe bool        `json:"retrySafe,omitempty"`
	Confirm   string      `json:"confirm,omitempty"`
	Key       string      `json:"key"`
	Risk      string      `json:"risk"`
	Access    string      `json:"access"`
	Inputs    []FieldSpec `json:"inputs"`
	Outputs   []FieldSpec `json:"outputs"`
}
type NodeSchema struct {
	Properties []FieldSpec  `json:"properties"`
	Events     []EventSpec  `json:"events"`
	Actions    []ActionSpec `json:"actions"`
}
type NodeType struct {
	Builtin bool       `json:"builtin,omitempty"`
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Kind    string     `json:"kind"`
	Version int64      `json:"version"`
	Schema  NodeSchema `json:"schema"`
}
type TypeRef struct {
	ID      string `json:"id"`
	Version int64  `json:"version"`
}
type TypeImpact struct {
	Breaking    []string `json:"breaking"`
	NextVersion int64    `json:"nextVersion"`
}
type PublishNodeType struct {
	Definition NodeType `json:"definition"`
	Reviewed   []string `json:"reviewed"`
}
type NodeEndpoint struct {
	ID           string   `json:"id"`
	Label        string   `json:"label"`
	Transport    string   `json:"transport"`
	Host         string   `json:"host"`
	Port         int      `json:"port"`
	Capabilities []string `json:"capabilities"`
}
type NodeRef struct {
	ID string `json:"id"`
}
type Node struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	TypeID   string `json:"typeId"`
	Version  int64  `json:"version"`
	Retired  bool   `json:"retired"`
}
type NodeDetail struct {
	Node
	Endpoints []NodeEndpoint `json:"endpoints"`
	Schema    NodeSchema     `json:"schema"`
}
type NodeChange struct {
	Action    string         `json:"action"`
	ID        string         `json:"id"`
	Revision  int64          `json:"revision"`
	Name      string         `json:"name"`
	TypeID    string         `json:"typeId"`
	Version   int64          `json:"version"`
	Endpoints []NodeEndpoint `json:"endpoints"`
}
type NodeImpact struct {
	Current              *NodeDetail `json:"current"`
	Breaking             []string    `json:"breaking"`
	Referenced           bool        `json:"referenced"`
	Frozen               bool        `json:"frozen"`
	RequiresConfirmation bool        `json:"requiresConfirmation"`
	// Deprecated: clients that gate the Review call on requiresProof need
	// a ticket for the same changes. Node edits never request identity.
	RequiresProof    bool              `json:"requiresProof"`
	CatalogReference bool              `json:"catalogReference,omitempty"`
	Groups           []NodeGroupEffect `json:"groups,omitempty"`
}
type NodeGroupEffect struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Revision  int64  `json:"revision"`
	Snapshots int    `json:"snapshots"`
}
type NodeRevision struct {
	Revision  int64 `json:"revision"`
	Version   int64 `json:"version"`
	Endpoints int   `json:"endpoints"`
	ChangedAt int64 `json:"changedAt"`
}
type NodeReview struct {
	Change NodeChange `json:"change"`
	Proof  Proof      `json:"proof,omitempty"`
}
type SaveNode struct {
	RequestID string     `json:"requestId,omitempty"`
	Change    NodeChange `json:"change"`
	Token     string     `json:"token"`
}
