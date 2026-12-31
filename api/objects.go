package api

// Callers identify a provider and an object. Scope and policy facts are
// resolved by that provider inside the authorization transaction.
type ObjectQuery struct {
	Module string `json:"module"`
}
type ObjectRef struct {
	Module string `json:"module"`
	ID     string `json:"id"`
}
type Object struct {
	ID       string `json:"id"`
	Scope    Scope  `json:"scope"`
	Revision int64  `json:"revision"`
}
type Source struct {
	MemberRevision  int64  `json:"memberRevision"`
	GroupID         string `json:"groupId"`
	Permission      string `json:"permission"`
	Version         int64  `json:"version"`
	BindingID       string `json:"bindingId"`
	BindingRevision int64  `json:"bindingRevision"`
	RoleID          string `json:"roleId"`
	RoleRevision    int64  `json:"roleRevision"`
	Scope           Scope  `json:"scope"`
	StartsAt        int64  `json:"startsAt"`
	EndsAt          int64  `json:"endsAt"`
}
type VisibleObject struct {
	Object
	Sources []Source `json:"sources"`
}
type ObjectCount struct {
	Count int `json:"count"`
}
type Operation struct {
	ID      string   `json:"id"`
	Sources []Source `json:"sources"`
}
type AuditEntry struct {
	Matched     []string `json:"matched,omitempty"`
	SubjectName string   `json:"subjectName,omitempty"`
	TargetName  string   `json:"targetName,omitempty"`
	Cause       string   `json:"cause,omitempty"`
	Subject     string   `json:"subject"`
	Target      string   `json:"target"`
	Action      string   `json:"action"`
	Outcome     string   `json:"outcome"`
	At          int64    `json:"at"`
}

// AuditQuery uses a space-local opaque cursor. Times are Unix milliseconds,
// with an inclusive start and an exclusive end. Zero means unbounded.
// With field "combined", query matches the operation. Each nonempty
// subject and target term must also match the same record.
type AuditQuery struct {
	Limit    int    `json:"limit,omitempty"`
	Category string `json:"category,omitempty"`
	Subject  string `json:"subject,omitempty"`
	Target   string `json:"target,omitempty"`
	Before   string `json:"before"`
	Field    string `json:"field"`
	Query    string `json:"query"`
	Outcome  string `json:"outcome"`
	Start    int64  `json:"start"`
	End      int64  `json:"end"`
}

type AuditPage struct {
	HasTrace bool         `json:"hasTrace,omitempty"`
	Items    []AuditEntry `json:"items"`
	Next     string       `json:"next"`
}
