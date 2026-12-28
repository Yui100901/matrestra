package api

// No credential or session secret is serializable in a response.
type Done struct {
	OK bool `json:"ok"`
}
type SetupStatus struct {
	Initialized bool     `json:"initialized"`
	Ready       bool     `json:"ready"`
	Choices     []string `json:"choices"`
}
type Bootstrap struct {
	Code        string   `json:"code"`
	Space       string   `json:"space"`
	Name        string   `json:"name"`
	Handle      string   `json:"handle"`
	DisplayName string   `json:"displayName"`
	Password    string   `json:"password"`
	Business    []string `json:"business"`
}
type Login struct {
	Space    string `json:"space"`
	Handle   string `json:"handle"`
	Password string `json:"password"`
}
type PasswordChange struct {
	Current string `json:"current"`
	Next    string `json:"next"`
}
type Member struct {
	PasswordChangeRequired bool   `json:"passwordChangeRequired,omitempty"`
	CanResetPassword       bool   `json:"canResetPassword,omitempty"`
	InstallationRoot       bool   `json:"installationRoot"`
	ID                     string `json:"id"`
	Handle                 string `json:"handle"`
	DisplayName            string `json:"displayName"`
	Kind                   string `json:"kind"`
	Enabled                bool   `json:"enabled"`
	Revision               int64  `json:"revision"`
}
type Space struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}
type Account struct {
	SpaceState string `json:"spaceState,omitempty"`
	// ViewKey partitions per-tab presentation state. It is neither a session
	// credential nor an ID accepted by session management.
	ViewKey                   string   `json:"viewKey"`
	PasswordChangeRecommended bool     `json:"passwordChangeRecommended"`
	Scoped                    []string `json:"scoped"`
	Member                    Member   `json:"member"`
	Space                     Space    `json:"space"`
	Spaces                    []Space  `json:"spaces"`
	MustChange                bool     `json:"mustChange"`
	ExpiresAt                 int64    `json:"expiresAt"`
	Permissions               []string `json:"permissions"`
	Revision                  int64    `json:"revision"`
}
type SwitchSpace struct {
	ID string `json:"id"`
}
type SpaceDetailQuery struct {
	ID string `json:"id"`
}

type SpaceDetail struct {
	Space          Space    `json:"space"`
	CanRename      bool     `json:"canRename"`
	CanListMembers bool     `json:"canListMembers"`
	Members        []Member `json:"members"`
}

type CreateSpace struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}
type AddMember struct {
	Handle          string `json:"handle"`
	DisplayName     string `json:"displayName"`
	Kind            string `json:"kind"`
	InitialPassword string `json:"initialPassword"`
}
type UpdateMember struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	Enabled  bool   `json:"enabled"`
}
type ActiveSession struct {
	Marker    string `json:"marker"`
	System    string `json:"system,omitempty"`
	Browser   string `json:"browser,omitempty"`
	ID        string `json:"id"`
	CreatedAt int64  `json:"createdAt"`
	ExpiresAt int64  `json:"expiresAt"`
	Current   bool   `json:"current"`
}
type RevokeSession struct {
	ID string `json:"id"`
}
