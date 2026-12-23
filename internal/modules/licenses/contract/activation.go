// Package contract defines the in-process activation and lease contracts.
package contract

import "errors"

var ErrQuota = errors.New("binding quota reached")

// Activation carries no authoritative device identity. It is passed only
// after device authentication and never stored or logged.
type Activation struct {
	InstallationID, ReleaseID, Key, RequestID string
}
type Activated struct {
	BindingID             string
	Generation, ExpiresAt int64
}

// Recall is consumed in the same writer transaction as a binding change.
// An empty binding ID applies to all bindings of the license.
type Recall struct {
	Space, LicenseID, BindingID, Reason string
	At, ExpiresAt                       int64
	SeatLimit                           int
}
