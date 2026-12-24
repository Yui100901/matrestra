package api

type ClientPrompt struct {
	RequestID string `json:"requestId"`
}

type ClientConsent struct {
	Name         string      `json:"name"`
	AppID        string      `json:"appId"`
	GrantID      string      `json:"grantId"`
	RedirectURI  string      `json:"redirectUri"`
	InstanceName string      `json:"instanceName"`
	Scope        ClientScope `json:"scope"`
	ExpiresAt    int64       `json:"expiresAt"`
}

type ClientDecision struct {
	RequestID string `json:"requestId"`
	Allow     bool   `json:"allow"`
}

type ClientRedirect struct {
	Location string `json:"location"`
}
