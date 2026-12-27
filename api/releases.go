package api

type ReleaseTarget struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
}
type ReleaseInput struct {
	ProjectID  string          `json:"projectId"`
	ArtifactID string          `json:"artifactId"`
	Targets    []ReleaseTarget `json:"targets"`
	Reason     string          `json:"reason"`
	Risk       string          `json:"risk"`
	DataChange bool            `json:"dataChange"`
	RestoreID  string          `json:"restoreId"`
}
type ReleaseRef struct {
	ID        string `json:"id"`
	ProjectID string `json:"projectId"`
	Revision  int64  `json:"revision"`
}
type ProductionRelease struct {
	ReleaseRef
	ArtifactID  string `json:"artifactId"`
	State       string `json:"state"`
	Reason      string `json:"reason"`
	Risk        string `json:"risk"`
	DataChange  bool   `json:"dataChange"`
	RestoreID   string `json:"restoreId"`
	Applicant   string `json:"applicant"`
	Approver    string `json:"approver"`
	Executor    string `json:"executor"`
	Decision    string `json:"decision"`
	Comment     string `json:"comment"`
	JobID       string `json:"jobId"`
	CreatedAt   int64  `json:"createdAt"`
	ExpiresAt   int64  `json:"expiresAt"`
	RequestedAt int64  `json:"requestedAt"`
	DecidedAt   int64  `json:"decidedAt"`
	StartedAt   int64  `json:"startedAt"`
	FinishedAt  int64  `json:"finishedAt"`
}
type ReleaseEvent struct {
	ID     string `json:"id"`
	Action string `json:"action"`
	At     int64  `json:"at"`
	Actor  string `json:"actor"`
	Detail string `json:"detail"`
}
type ReleaseDetail struct {
	ProductionRelease
	Targets []Deployment    `json:"targets"`
	Events  []ReleaseEvent  `json:"events"`
	Checks  []ArtifactCheck `json:"checks"`
	Actions []string        `json:"actions"`
}
type ReleasePage struct {
	Items       []ProductionRelease `json:"items"`
	CanRequest  bool                `json:"canRequest"`
	CanRollback bool                `json:"canRollback"`
	CanDecide   bool                `json:"canDecide"`
	CanExecute  bool                `json:"canExecute"`
	More        bool                `json:"more"`
}
type ReleaseQuery struct {
	ProjectID string `json:"projectId"`
	Offset    int    `json:"offset"`
}
type ReleaseCommand struct {
	ReleaseRef
	Action  string `json:"action"`
	Comment string `json:"comment"`
}
type ReleaseReview struct {
	Change ReleaseCommand `json:"change"`
	Proof  Proof          `json:"proof,omitempty"`
}
type ReleaseApply struct {
	Change ReleaseCommand `json:"change"`
	Token  string         `json:"token,omitempty"`
}
