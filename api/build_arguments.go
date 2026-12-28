package api

// BuildArgument maps a Dockerfile ARG to a pinned ordinary setting. Values
// are resolved by the worker and never embedded in the published graph.
type BuildArgument struct {
	Name    string     `json:"name"`
	SetID   string     `json:"setId"`
	Setting SettingRef `json:"setting"`
}
