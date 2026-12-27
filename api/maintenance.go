package api

// Names are compared separately from the identity revision. Changing a label
// must not invalidate credentials or approvals bound to the member.
type RenameMember struct {
	ID          string `json:"id"`
	Revision    int64  `json:"revision"`
	Previous    string `json:"previous"`
	DisplayName string `json:"displayName"`
}
type RenameSpace struct {
	ID       string `json:"id"`
	Previous string `json:"previous"`
	Name     string `json:"name"`
}

// A preview checks the account and member revision without credentials.
// The result is informational and cannot authorize a password change.
type MemberPasswordTarget struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
}

// Passwords are accepted in requests only. The browser generates a fresh
// random value locally and holds it until the operation has finished.
type MemberPassword struct {
	ID        string `json:"id"`
	Revision  int64  `json:"revision"`
	Temporary string `json:"temporary"`
}
type MemberPasswordReview struct {
	Change MemberPassword `json:"change"`
	Proof  Proof          `json:"proof"`
}
type MemberPasswordApply struct {
	Change MemberPassword `json:"change"`
	Token  string         `json:"token"`
}
