package api

// Permission IDs are immutable. Changing a capability's security semantics
// requires a new version, never a reinterpretation of existing grants.
type Permission struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Version  int64    `json:"version"`
	Risk     string   `json:"risk"`
	Scope    string   `json:"scope"`
	Policy   string   `json:"policy"`
	Requires []string `json:"requires"`
	Duties   []string `json:"duties"`
}

type AvailablePermission struct {
	Permission
	Enabled      bool     `json:"enabled"`
	Delegation   string   `json:"delegation"`
	LimitVersion int64    `json:"limitVersion"`
	Assignable   bool     `json:"assignable"`
	BlockedBy    []string `json:"blockedBy,omitempty"`
}
type Role struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Builtin     string   `json:"builtin"`
	State       string   `json:"state"`
	Revision    int64    `json:"revision"`
	Permissions []string `json:"permissions"`
}
type RoleCreate struct {
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
}
type RoleCopy struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	Name     string `json:"name"`
}
type RoleUpdate struct {
	ID          string   `json:"id"`
	Revision    int64    `json:"revision"`
	Name        string   `json:"name"`
	State       string   `json:"state"`
	Permissions []string `json:"permissions"`
}

// All four dimensions must be explicit. "*" grants a whole dimension.
// Each entry is a tuple, never four independently unioned sets.
type Scope struct {
	Project     string `json:"project"`
	Environment string `json:"environment"`
	Node        string `json:"node"`
	Object      string `json:"object"`
}
type Grant struct {
	MemberID     string  `json:"memberId"`
	RoleID       string  `json:"roleId"`
	RoleRevision int64   `json:"roleRevision"`
	StartsAt     int64   `json:"startsAt"`
	EndsAt       int64   `json:"endsAt"`
	Scopes       []Scope `json:"scopes"`
}
type Binding struct {
	GroupID  string `json:"groupId"`
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	Grant
	Revoked bool `json:"revoked"`
}
type Withdrawal struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
}
type Delegate struct {
	MemberID   string `json:"memberId"`
	Permission string `json:"permission"`
	Scope      Scope  `json:"scope"`
	StartsAt   int64  `json:"startsAt"`
	EndsAt     int64  `json:"endsAt"`
}
type Limit struct {
	Version  int64  `json:"version"`
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	Delegate
	Automatic bool `json:"automatic"`
	Revoked   bool `json:"revoked"`
}

// A view selects a read-only projection, never a member or space. The
// service obtains both identities and the visible resources from the session.
type AuthorizationViewQuery struct {
	Page string `json:"page"`
}

type Authorization struct {
	Targets     []PermissionTarget    `json:"targets"`
	Groups      []GrantGroup          `json:"groups"`
	Revision    int64                 `json:"revision"`
	Permissions []AvailablePermission `json:"permissions"`
	Roles       []Role                `json:"roles"`
	Bindings    []Binding             `json:"bindings"`
	Limits      []Limit               `json:"limits"`
}
