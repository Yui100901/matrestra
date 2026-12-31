// Package contract defines facts resolved by the device authority. None of
// these fields is a substitute for authentication or a commercial grant.
package contract

type Subject struct {
	Channel                                       string
	Space, NodeID, TypeID, DeviceID, SessionID    string
	KeyVersion, Generation, Capability, IdleUntil int64
}

// Record is resolved by the device authority inside a business transaction.
type Record struct {
	AgentDiagnostics bool
	Subject
	State                 string
	Revision, InviteUntil int64
}
type Invalidation struct {
	Space, DeviceID, NodeID, Reason string
	Generation, At                  int64
}
