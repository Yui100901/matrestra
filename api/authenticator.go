package api

type Authenticator struct {
	Enabled bool `json:"enabled"`
}

// Enrollment is returned once to this session before activation.
type Enrollment struct {
	Secret    string `json:"secret"`
	ExpiresAt int64  `json:"expiresAt"`
}
type ActivateAuthenticator struct {
	Code string `json:"code"`
}
