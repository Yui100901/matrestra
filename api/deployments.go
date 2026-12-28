package api

type DeployConfig struct {
	Remove    bool       `json:"remove,omitempty"`
	ID        string     `json:"id"`
	Revision  int64      `json:"revision"`
	ProjectID string     `json:"projectId"`
	Name      string     `json:"name"`
	Machine   ProjectUse `json:"machine"`
	Service   string     `json:"service"`
}
type TargetImpact struct {
	Target DeployTarget `json:"target"`
	User   string       `json:"user"`
	Plans  int          `json:"plans"`
}
type TargetReview struct {
	Config DeployConfig `json:"config"`
	Proof  Proof        `json:"proof,omitempty"`
}
type TargetApply struct {
	RequestID string       `json:"requestId,omitempty"`
	Config    DeployConfig `json:"config"`
	Token     string       `json:"token,omitempty"`
}
type DeployTarget struct {
	DeployConfig
	Stage             string `json:"stage"`
	Path              string `json:"path"`
	Fingerprint       string `json:"fingerprint"`
	PolicyRevision    int64  `json:"policyRevision"`
	CredentialVersion int64  `json:"credentialVersion"`
	Probe             bool   `json:"probe"`
}

// ProjectService can be registered before a server is available. Its stable
// key is also the service directory on each deploy target in this project.
type ProjectServiceAddress struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// The first entry is the primary source. Path is relative to the
// selected repository checkout, and "." denotes that checkout's root.
type ServiceRepository struct {
	Alias string `json:"alias"`
	Path  string `json:"path"`
}

type ProjectService struct {
	Tags         []string                `json:"tags,omitempty"`
	Repositories []ServiceRepository     `json:"repositories,omitempty"`
	ServiceType  string                  `json:"serviceType,omitempty"`
	Description  string                  `json:"description,omitempty"`
	Addresses    []ProjectServiceAddress `json:"addresses,omitempty"`
	Products     []string                `json:"products,omitempty"`
	Remove       bool                    `json:"remove,omitempty"`
	ProjectID    string                  `json:"projectId"`
	Service      string                  `json:"service"`
	Name         string                  `json:"name"`
	Revision     int64                   `json:"revision"`
}

// ProjectServiceChange can register the first server instance atomically.
type ProjectServiceChange struct {
	ProjectService
	Machine   *ProjectUse `json:"machine,omitempty"`
	RequestID string      `json:"requestId,omitempty"`
}

// ProjectServiceResult identifies the instance created by this registration,
// if any. The caller must re-read it with current project permissions before
// binding it to an execution graph. It is never a service input.
type ProjectServiceResult struct {
	ProjectService
	FirstTargetID string `json:"firstTargetId,omitempty"`
}

type TargetPage struct {
	Releases     []ServiceRelease `json:"releases,omitempty"`
	Services     []ProjectService `json:"services"`
	Targets      []DeployTarget   `json:"targets"`
	CanConfigure bool             `json:"canConfigure"`
	CanExecute   bool             `json:"canExecute"`
	CanDeploy    bool             `json:"canDeploy"`
	CanReconcile bool             `json:"canReconcile"`
}
type DeployInput struct {
	ProjectID  string `json:"projectId"`
	TargetID   string `json:"targetId"`
	Revision   int64  `json:"revision"`
	ArtifactID string `json:"artifactId"`
}
type DeployBaseline struct {
	Platform   string `json:"platform"`
	Slot       string `json:"slot"`
	Kind       string `json:"kind"`
	Digest     string `json:"digest"`
	Executable bool   `json:"executable"`
}
type DeployPlan struct {
	RunAs     string         `json:"runAs,omitempty"`
	ID        string         `json:"id"`
	Input     DeployInput    `json:"input"`
	Target    DeployTarget   `json:"target"`
	Artifact  Artifact       `json:"artifact"`
	Before    DeployBaseline `json:"before"`
	Member    string         `json:"member"`
	CreatedAt int64          `json:"createdAt"`
	ExpiresAt int64          `json:"expiresAt"`
}
type DeployRef struct {
	ProjectID string `json:"projectId"`
	ID        string `json:"id"`
}
type DeployReview struct {
	Ref   DeployRef `json:"ref"`
	Proof Proof     `json:"proof,omitempty"`
}
type DeployApply struct {
	Ref   DeployRef `json:"ref"`
	Token string    `json:"token"`
}

// ReconcileInfo is returned only when inspecting a deployment. Never
// persist an authorization decision in a deployment or a release plan.
type ReconcileInfo struct {
	Member            string `json:"member"`
	User              string `json:"user"`
	CredentialVersion int64  `json:"credentialVersion"`
}
type Deployment struct {
	Reconcile *ReconcileInfo `json:"reconcile,omitempty"`
	DeployPlan
	JobID      string         `json:"jobId"`
	RunID      string         `json:"runId"`
	Phase      string         `json:"phase"`
	Status     string         `json:"status"`
	Reason     string         `json:"reason"`
	After      DeployBaseline `json:"after"`
	Healthy    bool           `json:"healthy"`
	FinishedAt int64          `json:"finishedAt"`
}
type DeploymentPage struct {
	Items []Deployment `json:"items"`
	More  bool         `json:"more"`
}
type DeploymentQuery struct {
	ProjectID string `json:"projectId"`
	Offset    int    `json:"offset"`
}
