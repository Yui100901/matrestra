package api

type RuleRef struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
}
type ArtifactBinding struct {
	End       string `json:"end"`
	Output    string `json:"output"`
	Parameter string `json:"parameter"`
}
type RuleSpec struct {
	Artifacts       []ArtifactBinding `json:"artifacts,omitempty"`
	Artifact        *ArtifactBinding  `json:"artifact,omitempty"`
	GraphID         string            `json:"graphId"`
	Version         int64             `json:"version"`
	Entry           string            `json:"entry"`
	Source          string            `json:"source"`
	Inputs          []GraphValue      `json:"inputs"`
	Project         ProjectUse        `json:"project"`
	Issuer          string            `json:"issuer"`
	Event           string            `json:"event"`
	MaxAgeSeconds   int               `json:"maxAgeSeconds"`
	Cron            string            `json:"cron"`
	Zone            string            `json:"zone"`
	CooldownSeconds int               `json:"cooldownSeconds"`
	Upstream        GraphRef          `json:"upstream"`
}
type GraphRule struct {
	RuleRef
	Spec    RuleSpec `json:"spec"`
	Enabled bool     `json:"enabled"`
	Member  string   `json:"member"`
	NextAt  int64    `json:"nextAt"`
	LastAt  int64    `json:"lastAt"`
}
type RuleChange struct {
	RuleRef
	Action string   `json:"action"`
	Spec   RuleSpec `json:"spec"`
}
type RuleImpact struct {
	Member       string `json:"member"`
	Confirmation bool   `json:"confirmation"`
	Verification bool   `json:"verification"`
}
type RuleReview struct {
	Change RuleChange `json:"change"`
	Proof  Proof      `json:"proof,omitempty"`
}
type RuleApply struct {
	Preset    *FlowPresetRef `json:"preset,omitempty"`
	Fanout    bool           `json:"fanout,omitempty"`
	Change    RuleChange     `json:"change"`
	Token     string         `json:"token,omitempty"`
	RequestID string         `json:"requestId,omitempty"`
}
type RuleInvoke struct {
	RuleRef
	Key    string       `json:"key"`
	Inputs []GraphValue `json:"inputs"`
}
type RuleLog struct {
	RuleID   string `json:"ruleId"`
	Revision int64  `json:"revision"`
	Entry    string `json:"entry"`
	Source   string `json:"source"`
	Actor    string `json:"actor"`
	At       int64  `json:"at"`
	Reason   string `json:"reason"`
	RunID    string `json:"runId"`
}
type GraphRules struct {
	Rules   []GraphRule `json:"rules"`
	History []RuleLog   `json:"history"`
}
type RuleTrial struct {
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason"`
	NextAt  int64  `json:"nextAt"`
}
type RuleOutcome struct {
	Reason string `json:"reason"`
	RunID  string `json:"runId"`
}
