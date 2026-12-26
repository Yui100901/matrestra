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
	UpdatedAt  int64  `json:"updatedAt,omitempty"`
}
type CatalogQuery struct {
	// ID is for a single authorized detail, never a saved view or an export.
	ID             string         `json:"id,omitempty"`
	Conditions     []CatalogValue `json:"conditions,omitempty"`
	Keyword        string         `json:"keyword"`
	Kind           string         `json:"kind"`
	IncludeRetired bool           `json:"includeRetired"`
	Offset         int            `json:"offset"`
	Limit          int            `json:"limit"`
}

// A view contains query criteria, never results, selection or pagination.
type CatalogView struct {
	ID       string       `json:"id"`
	Revision int64        `json:"revision"`
	Name     string       `json:"name"`
	Query    CatalogQuery `json:"query"`
}
type CatalogViewRef struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
}

// CatalogRelation carries only the authorized destination. Reference
// configuration, device credentials and installation keys stay with the owner.
type CatalogRelation struct {
	Kind          string `json:"kind"`
	ID            string `json:"id"`
	Name          string `json:"name"`
	EnvironmentID string `json:"environmentId,omitempty"`
	Environment   string `json:"environment,omitempty"`
}

type CatalogPage struct {
	OpenOwner       bool              `json:"openOwner,omitempty"`
	Related         []CatalogRelation `json:"related,omitempty"`
	Items           []Resource        `json:"items"`
	Total           int               `json:"total"`
	Schema          *CatalogSchema    `json:"schema,omitempty"`
	Profiles        []CatalogProfile  `json:"profiles,omitempty"`
	DocumentTargets []string          `json:"documentTargets,omitempty"`
}
