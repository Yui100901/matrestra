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
	Proof    Proof `json:"proof,omitempty"`
}
type SMTPImpact struct {
	Previous    SMTP `json:"previous"`
	Subscribers int  `json:"subscribers"`
	Queued      int  `json:"queued"`
	Sending     int  `json:"sending"`
	Pending     int  `json:"pending"`
}
type SMTPApply struct {
	Settings SMTP   `json:"settings"`
	Token    string `json:"token"`
}
type SMTPTest struct {
	Revision int64  `json:"revision"`
	Token    string `json:"token"`
}
type EmailProfile struct {
	Minimum       string `json:"minimum"`
	Ready         bool   `json:"ready"`
	Channel       int64  `json:"channel"`
	Verified      bool   `json:"verified"`
	Masked        string `json:"masked"`
	PendingMasked string `json:"pendingMasked"`
	PendingUntil  int64  `json:"pendingUntil"`
	Revision      int64  `json:"revision"`
	Devices       bool   `json:"devices"`
	Services      bool   `json:"services"`
	Mounts        bool   `json:"mounts"`
	Workflows     bool   `json:"workflows"`
}
type EmailReview struct {
	Action   string `json:"action,omitempty"`
	Address  string `json:"address,omitempty"`
	Revision int64  `json:"revision,omitempty"`
	Proof    Proof  `json:"proof,omitempty"`
}
type EmailRequest struct {
	Address string `json:"address"`
	Token   string `json:"token"`
}
type EmailVerify struct {
	Code string `json:"code"`
}
type EmailPreferences struct {
	Minimum   string `json:"minimum,omitempty"`
	Revision  int64  `json:"revision"`
	Devices   bool   `json:"devices"`
	Services  bool   `json:"services"`
	Mounts    *bool  `json:"mounts,omitempty"`
	Workflows *bool  `json:"workflows,omitempty"`
	Remove    bool   `json:"remove"`
	Token     string `json:"token,omitempty"`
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
	Proof    Proof        `json:"proof,omitempty"`
}
type MailDecisionApply struct {
	Decision MailDecision `json:"decision"`
	Token    string       `json:"token"`
}
