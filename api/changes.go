package api

// Exactly one variant. The revision is the whole space revision, in
// addition to the existing optimistic checks on roles and bindings.
type RoleChange struct {
	Revision    int64        `json:"revision"`
	Create      *RoleCreate  `json:"create,omitempty"`
	Copy        *RoleCopy    `json:"copy,omitempty"`
	Update      *RoleUpdate  `json:"update,omitempty"`
	Grant       *Grant       `json:"grant,omitempty"`
	CreateGroup *GroupCreate `json:"createGroup,omitempty"`
	UpdateGroup *GroupUpdate `json:"updateGroup,omitempty"`
	Withdraw    *Withdrawal  `json:"withdraw,omitempty"`
}

type ChangeImpact struct {
	Added     []string    `json:"added"`
	Removed   []string    `json:"removed"`
	Members   []string    `json:"members"`
	Affected  []string    `json:"affected"`
	Remaining []string    `json:"remaining"`
	Reviews   []ReviewRef `json:"reviews"`
	ExpiresAt int64       `json:"expiresAt"`
	Token     string      `json:"token"`
}

type ConfirmChange struct {
	Change    RoleChange `json:"change"`
	ExpiresAt int64      `json:"expiresAt"`
	Token     string     `json:"token"`
}
type ChangeReceipt struct {
	GroupID   string `json:"groupId,omitempty"`
	RoleID    string `json:"roleId"`
	BindingID string `json:"bindingId"`
}
