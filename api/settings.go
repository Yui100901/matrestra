package api

// SettingScope is an ordered hierarchy. Both fields empty means the
// current space. An environment always belongs to exactly one project.
type SettingScope struct {
	ProjectID   string `json:"projectId"`
	Environment string `json:"environment"`
}
type SettingRef struct {
	ID      string `json:"id"`
	Version int64  `json:"version"`
}
type Setting struct {
	SettingScope
	SettingRef
	Name   string      `json:"name"`
	Kind   string      `json:"kind"`
	Value  string      `json:"value"`
	Source *SettingRef `json:"source,omitempty"`
	Change string      `json:"change"`
	Member string      `json:"member"`
	At     int64       `json:"at"`
}
type SettingsPage struct {
	Values   []Setting `json:"values"`
	Editable bool      `json:"editable"`
}
type SettingChange struct {
	SettingScope
	Base   SettingRef  `json:"base"`
	Name   string      `json:"name"`
	Kind   string      `json:"kind"`
	Value  string      `json:"value"`
	Source *SettingRef `json:"source,omitempty"`
	Change string      `json:"change"`
}
type SettingUse struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Version int64  `json:"version"`
	Pinned  int64  `json:"pinned"`
}
type SettingHistory struct {
	Versions []Setting    `json:"versions"`
	Users    []SettingUse `json:"users"`
}

// The graph inspector asks for only the two values it can compare. Do not
// include change notes, editor identities, aliases or lists of dependent graphs.
type SettingPinQuery struct {
	Refs []SettingRef `json:"refs"`
}
type SettingPin struct {
	SettingRef
	ProjectName     string `json:"projectName"`
	EnvironmentName string `json:"environmentName"`
	Name            string `json:"name"`
	Kind            string `json:"kind"`
	Value           string `json:"value"`
	LatestVersion   int64  `json:"latestVersion"`
	LatestValue     string `json:"latestValue"`
}
type SettingPins struct {
	Items []SettingPin `json:"items"`
}
type SettingImpact struct {
	Before     *Setting     `json:"before,omitempty"`
	Value      string       `json:"value"`
	Version    int64        `json:"version"`
	Inheriting []string     `json:"inheriting"`
	More       bool         `json:"more"`
	Users      []SettingUse `json:"users"`
	Stamp      string       `json:"stamp"`
}
type SettingReview struct {
	Change SettingChange `json:"change"`
	Stamp  string        `json:"stamp"`
	Proof  Proof         `json:"proof,omitempty"`
}
type SettingApply struct {
	Change SettingChange `json:"change"`
	Token  string        `json:"token"`
}
