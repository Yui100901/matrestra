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
