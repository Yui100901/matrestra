package api

// Selecting an object uses only its stable ID and provider. Neither the
// requesting member nor the inspector may assert scope or policy facts.
type PermissionQuery struct {
	MemberID string     `json:"memberId"`
	Target   *ObjectRef `json:"target,omitempty"`
}
type PermissionTarget struct {
	Name string `json:"name,omitempty"`
	Object
	Module string `json:"module"`
}
type ObjectActions struct {
	PermissionTarget
	Actions     []string `json:"actions"`
	Conditional []string `json:"conditional"`
	Sources     []Source `json:"sources"`
}

// PermissionLabel is restricted to decisions in this response. Looking up
// human-readable action names must not require access to the role directory.
type PermissionLabel struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type Capabilities struct {
	// SpaceValidUntil is the earliest instant an included space permission
	// could lose its last active source. Omitted when none has a deadline.
	SpaceValidUntil int64             `json:"spaceValidUntil,omitempty"`
	MemberID        string            `json:"memberId"`
	Revision        int64             `json:"revision"`
	Permissions     []string          `json:"permissions"`
	Objects         []ObjectActions   `json:"objects"`
	Labels          []PermissionLabel `json:"labels"`
}
