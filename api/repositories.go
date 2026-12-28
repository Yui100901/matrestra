package api

type RepoOrigin struct {
	SSH        bool   `json:"ssh,omitempty"`
	ProjectID  string `json:"projectId,omitempty"`
	Name       string `json:"name"`
	Repository string `json:"repository"`
	Private    bool   `json:"private"`
}
type RepoModule struct {
	Path   string `json:"path"`
	Origin string `json:"origin"`
}
type RepoSpec struct {
	Alias        string       `json:"alias"`
	Origin       string       `json:"origin"`
	Kind         string       `json:"kind"`
	Ref          string       `json:"ref"`
	Directory    string       `json:"directory"`
	LFS          bool         `json:"lfs"`
	Submodules   []RepoModule `json:"submodules"`
	CredentialID string       `json:"credentialId"`
	Version      int64        `json:"version"`
}
type RepoSet struct {
	ProjectID string     `json:"projectId"`
	Revision  int64      `json:"revision"`
	Items     []RepoSpec `json:"items"`
}
type RepoConsumer struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	Alias    string `json:"alias"`
	Method   string `json:"method"`
}
type RepoImpact struct {
	RequiresConfirmation bool           `json:"requiresConfirmation"`
	RecentLocks          []string       `json:"recentLocks"`
	OriginsChanged       bool           `json:"originsChanged"`
	Locks                int            `json:"locks"`
	Bindings             []RepoConsumer `json:"bindings"`
}
type RepoReview struct {
	Set   RepoSet `json:"set"`
	Proof Proof   `json:"proof,omitempty"`
}
type RepoApply struct {
	Set   RepoSet `json:"set"`
	Token string  `json:"token,omitempty"`
}
type RepoRef struct {
	ProjectID string       `json:"projectId"`
	Revision  int64        `json:"revision"`
	Choices   []RepoChoice `json:"choices,omitempty"`
}

// A one-time checkout keeps the saved project definition and pins the user's
// observed commit. Only the alias and revision can be selected, never a URL.
type RepoChoice struct {
	Alias  string `json:"alias"`
	Kind   string `json:"kind"`
	Ref    string `json:"ref"`
	Commit string `json:"commit"`
}
type RepoHistoryQuery struct {
	ProjectID string `json:"projectId"`
	Offset    int    `json:"offset"`
	ID        string `json:"id,omitempty"`
	ForRun    bool   `json:"forRun,omitempty"`
}
type RepoHistoryPage struct {
	Items []RepoLock `json:"items"`
	More  bool       `json:"more"`
}
type RepoPin struct {
	Alias             string `json:"alias"`
	Kind              string `json:"kind,omitempty"`
	Directory         string `json:"directory"`
	Origin            string `json:"origin"`
	Ref               string `json:"ref"`
	Commit            string `json:"commit"`
	CredentialVersion int64  `json:"credentialVersion"`
}
type RepoLock struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"projectId"`
	Revision  int64     `json:"revision"`
	CreatedAt int64     `json:"createdAt"`
	Digest    string    `json:"digest"`
	Bytes     int64     `json:"bytes"`
	Files     *int      `json:"files,omitempty"`
	Pins      []RepoPin `json:"pins"`
}
type RepoPage struct {
	Set         RepoSet      `json:"set"`
	Origins     []RepoOrigin `json:"origins"`
	Locks       []RepoLock   `json:"locks"`
	CanManage   bool         `json:"canManage"`
	CanCheckout bool         `json:"canCheckout"`
}
