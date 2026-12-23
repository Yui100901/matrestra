package api

type ReviewRef struct {
	Module   string `json:"module"`
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
}

// Review contains no cross-space principal information. The authenticated
// member and the server-resolved target are the only sources of identity.
type Review struct {
	ReviewRef
	TargetID       string `json:"targetId"`
	TargetRevision int64  `json:"targetRevision"`
	State          string `json:"state"`
	ExpiresAt      int64  `json:"expiresAt"`
}
