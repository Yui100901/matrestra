package api

type RepoTrigger struct {
	TagPattern              string  `json:"tagPattern,omitempty"`
	BuildOnFirstObservation bool    `json:"buildOnFirstObservation,omitempty"`
	ID                      string  `json:"id"`
	Revision                int64   `json:"revision"`
	ProjectID               string  `json:"projectId"`
	Alias                   string  `json:"alias"`
	Method                  string  `json:"method"`
	Rule                    RuleRef `json:"rule"`
	Input                   string  `json:"input"`
	CredentialID            string  `json:"credentialId"`
	Version                 int64   `json:"version"`
	Seconds                 int     `json:"seconds"`
	Enabled                 bool    `json:"enabled"`
}
type RepoHookCommand struct {
	Trigger RepoTrigger `json:"trigger"`
	Action  string      `json:"action,omitempty"`
}
type RepoHookImpact struct {
	PreviousMember string `json:"previousMember,omitempty"`
	Member         string `json:"member"`
	SourceRevision int64  `json:"sourceRevision"`
	Origin         string `json:"origin"`
	Kind           string `json:"kind"`
	Ref            string `json:"ref"`
	Last           string `json:"last"`
}
type RepoHookReview struct {
	Action  string      `json:"action,omitempty"`
	Trigger RepoTrigger `json:"trigger"`
	Proof   Proof       `json:"proof,omitempty"`
}
type RepoHookApply struct {
	Trigger RepoTrigger `json:"trigger"`
	Token   string      `json:"token,omitempty"`
}
type RepoHookRef struct {
	Token    string `json:"token"`
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
}
type RepoLookup struct {
	ProjectID string `json:"projectId"`
	Delivery  string `json:"delivery"`
}
type RepoReceipt struct {
	Tag      string `json:"tag,omitempty"`
	Tracking string `json:"tracking"`
	Delivery string `json:"delivery"`
	Alias    string `json:"alias"`
	At       int64  `json:"at"`
	Method   string `json:"method"`
	Decision string `json:"decision"`
	Result   string `json:"result"`
	Commit   string `json:"commit"`
	LockID   string `json:"lockId"`
	RunID    string `json:"runId"`
}
type RepoHooks struct {
	Triggers  []RepoTrigger `json:"triggers"`
	Receipts  []RepoReceipt `json:"receipts"`
	CanManage bool          `json:"canManage"`
}
type HookReply struct {
	Tracking string `json:"tracking"`
	Decision string `json:"decision"`
}
