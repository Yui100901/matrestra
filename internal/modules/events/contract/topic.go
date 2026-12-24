// Package contract describes the limited journal interface used by subscribers.
package contract

// Topic is assembled by a trusted resolver, never from a public query.
type Topic struct {
	NodeID string `json:"node"`
	Field  string `json:"field"`
}
