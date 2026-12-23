package api

// Every change names both the grant group and the current role revision.
// Expanding the target set or the membership requires fresh delegation.
type GroupSelection struct {
	RoleRevision int64    `json:"roleRevision"`
	MemberIDs    []string `json:"memberIds"`
	Scopes       []Scope  `json:"scopes"`
}
type GroupCreate struct {
	Name     string `json:"name"`
	RoleID   string `json:"roleId"`
	StartsAt int64  `json:"startsAt"`
	EndsAt   int64  `json:"endsAt"`
	GroupSelection
}
type GroupUpdate struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	GroupSelection
}
type GrantGroup struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	OwnerID  string `json:"ownerId"`
	GroupCreate
}
