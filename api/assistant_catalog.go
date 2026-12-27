package api

// A catalog entry never carries a key or an executable path.
type AssistantEndpoint struct {
	ID        string `json:"id"`
	Model     string `json:"model"`
	Endpoint  string `json:"endpoint"`
	Adapter   string `json:"adapter"`
	TimeoutMS int    `json:"timeoutMs"`
}
type AssistantCatalogItem struct {
	AssistantEndpoint
	Installed bool   `json:"installed"`
	Target    string `json:"target"`
	Version   int64  `json:"version"`
}
type AssistantCatalog struct {
	Catalog       string                 `json:"catalog"`
	Models        []AssistantCatalogItem `json:"models"`
	Adapters      []string               `json:"adapters"`
	InvalidPreset bool                   `json:"invalidPreset"`
}
type AssistantCatalogChange struct {
	Catalog string            `json:"catalog"`
	Action  string            `json:"action"`
	Item    AssistantEndpoint `json:"item"`
}
type AssistantCatalogApply struct {
	Change AssistantCatalogChange `json:"change"`
	Token  string                 `json:"token"`
}
type AssistantModelTest struct {
	Catalog string `json:"catalog"`
	ID      string `json:"id"`
}
type AssistantModelProbe struct {
	State      string `json:"state"`
	DurationMS int64  `json:"durationMs"`
	Version    int64  `json:"version"`
}
