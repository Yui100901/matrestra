package api

// A blank project addresses the current space. A service may override a
// project for all its artifacts or for one specific build environment.
type ArtifactRetentionScope struct {
	ProjectID   string `json:"projectId"`
	Service     string `json:"service"`
	Environment string `json:"environment"`
}
type RetentionValues struct {
	MaxBuilds int64 `json:"maxBuilds"`
	MaxDays   int64 `json:"maxDays"`
}
type ArtifactRetentionPolicy struct {
	ArtifactRetentionScope
	Values    RetentionValues `json:"values"`
	Inherited RetentionValues `json:"inherited"`
	Effective RetentionValues `json:"effective"`
	Stamp     string          `json:"stamp"`
	Editable  bool            `json:"editable"`
}
type ArtifactRetentionChange struct {
	ArtifactRetentionScope
	Values RetentionValues `json:"values"`
	Stamp  string          `json:"stamp"`
}
type ArtifactKeep struct {
	ArtifactRef
	Keep bool `json:"keep"`
}
type ArtifactCandidate struct {
	ID        string `json:"id"`
	Product   string `json:"product"`
	BuildID   string `json:"buildId"`
	Digest    string `json:"digest"`
	Bytes     int64  `json:"bytes"`
	CreatedAt int64  `json:"createdAt"`
	Rank      int64  `json:"rank"`
	Reason    string `json:"reason"`
}
type ArtifactCleanupPage struct {
	Items     []ArtifactCandidate `json:"items"`
	Protected int                 `json:"protected"`
	More      bool                `json:"more"`
	Next      int                 `json:"next"`
}
type ArtifactCleanupItem struct {
	ID     string `json:"id"`
	Digest string `json:"digest"`
}
type ArtifactSelection struct {
	ProjectID string                `json:"projectId"`
	Items     []ArtifactCleanupItem `json:"items"`
}
type ArtifactCleanupApply struct {
	Selection ArtifactSelection `json:"selection"`
	Token     string            `json:"token"`
}
