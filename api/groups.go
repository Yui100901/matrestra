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

// The group endpoints also accept a signed authorization preview. Its
// space revision is independent of the group and role revisions.
type GroupConfirmation struct {
	SpaceRevision int64  `json:"spaceRevision"`
	Token         string `json:"token"`
	ExpiresAt     int64  `json:"expiresAt"`
}
type CreateGroupRequest struct {
	GroupCreate
	Confirmation *GroupConfirmation `json:"confirmation,omitempty"`
}
type UpdateGroupRequest struct {
	GroupUpdate
	Confirmation *GroupConfirmation `json:"confirmation,omitempty"`
}

type GrantGroup struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	OwnerID  string `json:"ownerId"`
	GroupCreate
}
