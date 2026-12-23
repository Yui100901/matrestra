package api

// Selecting an object uses only its stable ID and provider. Neither the
// requesting member nor the inspector may assert scope or policy facts.
type PermissionQuery struct {
	MemberID string     `json:"memberId"`
	Target   *ObjectRef `json:"target,omitempty"`
}
type PermissionTarget struct {
	Object
	Module string `json:"module"`
}
type ObjectActions struct {
	PermissionTarget
	Actions     []string `json:"actions"`
	Conditional []string `json:"conditional"`
	Sources     []Source `json:"sources"`
}
type Capabilities struct {
	MemberID    string          `json:"memberId"`
	Revision    int64           `json:"revision"`
	Permissions []string        `json:"permissions"`
	Objects     []ObjectActions `json:"objects"`
}
