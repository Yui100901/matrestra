// Package contract defines the in-process port used by group and scene
// implementations. A submitted intent alone never authorizes a dispatch.
package contract

import (
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Plan is produced by the server inside its writer transaction. No session
// token, key, seat credential or client-supplied URL is persisted.
type Plan struct {
	// A trusted parent can shorten, never extend, an action's timeout.
	NotAfter         int64 `json:"notAfter,omitempty"`
	View             api.ActionPreview
	Actor            access.Subject
	Stamp            string
	DeviceID, TypeID string
	KeyVersion       int64
	Spec             api.ActionSpec
	Expected         string
	License          string
	Endpoint         *api.NodeEndpoint
}

type Origin struct {
	Source string
	Parent string
}

type Dispatch struct {
	OperationID string
	Plan        Plan
	Origin      Origin
}
