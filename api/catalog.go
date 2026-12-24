package api

// Resource is an intentionally narrow projection. Addresses, configuration,
// credential references and raw capability payloads stay with their owner.
type Resource struct {
	Object
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Owner      string `json:"owner"`
	Retired    bool   `json:"retired"`
	Historical bool   `json:"historical"`
}
type CatalogQuery struct {
	Keyword        string `json:"keyword"`
	Kind           string `json:"kind"`
	IncludeRetired bool   `json:"includeRetired"`
	Offset         int    `json:"offset"`
	Limit          int    `json:"limit"`
}
type CatalogPage struct {
	Items    []Resource       `json:"items"`
	Total    int              `json:"total"`
	Schema   *CatalogSchema   `json:"schema,omitempty"`
	Profiles []CatalogProfile `json:"profiles,omitempty"`
}
