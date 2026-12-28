package api

// A route accepts exactly one typed build output. All pinned instances
// in a route must implement the same service, environment and stage.
type FanoutRoute struct {
	Name    string       `json:"name"`
	Product BuildProduct `json:"product"`
	Targets []string     `json:"targets"`
	Batch   int          `json:"batch"`
}
type FanoutSpec struct {
	ProjectID  string        `json:"projectId"`
	Name       string        `json:"name"`
	Profile    string        `json:"profile"`
	Repository bool          `json:"repository"`
	LockID     string        `json:"lockId,omitempty"`
	Routes     []FanoutRoute `json:"routes"`
}
type FanoutPreview struct {
	Digest string       `json:"digest"`
	Build  GraphDraft   `json:"build"`
	Deploy []GraphDraft `json:"deploy"`
}
type FanoutCreate struct {
	Spec      FanoutSpec `json:"spec"`
	Digest    string     `json:"digest"`
	RequestID string     `json:"requestId"`
}
type FanoutCreated struct {
	Build  string   `json:"build"`
	Deploy []string `json:"deploy"`
}
type FanoutLink struct {
	Build   GraphRef     `json:"build"`
	Deploy  GraphRef     `json:"deploy"`
	Product BuildProduct `json:"product"`
	State   string       `json:"state"`
	Rule    *RuleSpec    `json:"rule,omitempty"`
}
