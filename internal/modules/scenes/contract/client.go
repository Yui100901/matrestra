package contract

// Client holds only server-side identifiers of a checked application grant.
// A control token, user session or device credential must never be stored here.
type Client struct {
	Space, AppID, Subject, GrantID, SessionID, Stamp string
	TimeoutSeconds                                   int64
}
