package api

// SMTP contains only routing metadata and a pinned vault reference.
// No password, recipient or verification material is returned.
type SMTP struct {
	Host         string `json:"host"`
	Port         int    `json:"port"`
	Username     string `json:"username"`
	From         string `json:"from"`
	CredentialID string `json:"credentialId"`
	Version      int64  `json:"version"`
	Revision     int64  `json:"revision"`
	Enabled      bool   `json:"enabled"`
}
type SMTPReview struct {
	Settings SMTP  `json:"settings"`
	Proof    Proof `json:"proof"`
}
type SMTPApply struct {
	Settings SMTP   `json:"settings"`
	Token    string `json:"token"`
}
type EmailProfile struct {
	Ready        bool   `json:"ready"`
	Verified     bool   `json:"verified"`
	Masked       string `json:"masked"`
	PendingUntil int64  `json:"pendingUntil"`
	Revision     int64  `json:"revision"`
	Devices      bool   `json:"devices"`
	Services     bool   `json:"services"`
}
type EmailReview struct {
	Address string `json:"address"`
	Proof   Proof  `json:"proof"`
}
type EmailRequest struct {
	Address string `json:"address"`
	Token   string `json:"token"`
}
type EmailVerify struct {
	Code string `json:"code"`
}
type EmailPreferences struct {
	Revision int64 `json:"revision"`
	Devices  bool  `json:"devices"`
	Services bool  `json:"services"`
	Remove   bool  `json:"remove"`
}
type MailQuery struct {
	Before   int64 `json:"before"`
	Failures bool  `json:"failures"`
	All      bool  `json:"all"`
}
type MailItem struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	State    string `json:"state"`
	Reason   string `json:"reason"`
	Attempts int    `json:"attempts"`
	At       int64  `json:"at"`
	NextAt   int64  `json:"nextAt"`
	CanRetry bool   `json:"canRetry"`
}
type MailPage struct {
	Items []MailItem `json:"items"`
	Next  int64      `json:"next"`
}
type MailDecision struct {
	ID     string `json:"id"`
	Action string `json:"action"`
}
type MailDecisionReview struct {
	Decision MailDecision `json:"decision"`
	Proof    Proof        `json:"proof"`
}
type MailDecisionApply struct {
	Decision MailDecision `json:"decision"`
	Token    string       `json:"token"`
}
