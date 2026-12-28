package api

type PortalQuery struct {
	Search    string `json:"search"`
	Tag       string `json:"tag"`
	ProjectID string `json:"projectId"`
	Favorites bool   `json:"favorites"`
	Offset    int    `json:"offset"`
}

type PortalFavorite struct {
	ProjectID string `json:"projectId"`
	Service   string `json:"service"`
	Revision  int64  `json:"revision"`
	Favorite  bool   `json:"favorite"`
}

type PortalService struct {
	PortalFavorite
	ProjectName string                  `json:"projectName"`
	Name        string                  `json:"name"`
	Tags        []string                `json:"tags"`
	Addresses   []ProjectServiceAddress `json:"addresses"`
}

type PortalOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type PortalPage struct {
	Projects []PortalOption  `json:"projects"`
	Tags     []string        `json:"tags"`
	Items    []PortalService `json:"items"`
	Total    int             `json:"total"`
}
