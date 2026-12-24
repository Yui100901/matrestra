package api

// References are selected by the caller. Only the owning modules can
// produce facts, object scopes and grant snapshots.
type AssistantSource struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}
type AssistantSources struct {
	Sources []AssistantSource `json:"sources"`
}
type AssistantCitation struct {
	Source  AssistantSource `json:"source"`
	Number  int             `json:"number"`
	State   string          `json:"state"`
	Summary string          `json:"summary"`
}
type AssistantContext struct {
	Revision  string              `json:"revision"`
	Citations []AssistantCitation `json:"citations"`
}
