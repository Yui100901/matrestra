package api

type AssistantStatus struct {
	State    string `json:"state"`
	Protocol int    `json:"protocol"`
}

type AssistantCheck struct {
	Protocol int `json:"protocol"`
}
