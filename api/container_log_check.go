package api

// Only a previously registered log source may be sampled. Neither a
// selector nor a keyword list can be injected into a diagnostics request.
type ContainerLogQuery struct {
	Target      ContainerTarget `json:"target"`
	ContainerID string          `json:"containerId"`
	Source      LogRef          `json:"source"`
}
type ContainerLogCheck struct {
	ObservedAt int64 `json:"observedAt"`
	Lines      int   `json:"lines"`
	Matched    int   `json:"matched"`
	Warnings   int   `json:"warnings"`
	Errors     int   `json:"errors"`
	Partial    bool  `json:"partial"`
}
