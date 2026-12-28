package api

// With no project selected this is the current space. Environments and
// named sets are separate, mutually exclusive children of a project.
type SettingScope struct {
	SetID       string `json:"setId,omitempty"`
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
	Set      *VariableSet `json:"set,omitempty"`
	Values   []Setting    `json:"values"`
	Editable bool         `json:"editable"`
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
	SetRevision int64        `json:"setRevision,omitempty"`
	Fallback    *Setting     `json:"fallback,omitempty"`
	Before      *Setting     `json:"before,omitempty"`
	Value       string       `json:"value"`
	Version     int64        `json:"version"`
	Inheriting  []string     `json:"inheriting"`
	More        bool         `json:"more"`
	Users       []SettingUse `json:"users"`
	Stamp       string       `json:"stamp"`
}
type SettingReview struct {
	Change SettingChange `json:"change"`
	Stamp  string        `json:"stamp"`
	Proof  Proof         `json:"proof,omitempty"`
}

// Variables in one edit share a scope and are applied atomically. Referenced
// versions in each base are checked against the currently effective layer.
type VariableEdit struct {
	Base   SettingRef `json:"base"`
	Name   string     `json:"name"`
	Kind   string     `json:"kind"`
	Value  string     `json:"value"`
	Remove bool       `json:"remove,omitempty"`
}
type VariableBatch struct {
	SettingScope
	Items  []VariableEdit `json:"items"`
	Change string         `json:"change"`
}
type VariablePreview struct {
	Impacts []SettingImpact `json:"impacts"`
	Stamp   string          `json:"stamp"`
}
type VariableReview struct {
	Batch VariableBatch `json:"batch"`
	Stamp string        `json:"stamp"`
}
type VariableApply struct {
	Batch VariableBatch `json:"batch"`
	Token string        `json:"token"`
}

type SettingApply struct {
	Change SettingChange `json:"change"`
	Token  string        `json:"token"`
}
