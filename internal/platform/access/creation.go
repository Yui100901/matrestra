package access

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/json"
	"regexp"
)

var requestUUID = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$`)

// CreationID scopes a retry to one member, space and kind of resource. A
// repeated request collides with the original row even if its name changed.
// Callers must authorize first, then insert (never upsert) and return a
// conflict on an existing ID. An ID is not an authorization or a receipt.
// Clients predating request IDs retain their server-generated random IDs.
func CreationID(a Subject, operation, requestID string) (string, error) {
	if requestID == "" {
		return rand.Text(), nil
	}
	if a.Space == "" || a.Member == "" || operation == "" || !requestUUID.MatchString(requestID) {
		return "", ErrInvalid
	}
	key, err := json.Marshal([5]string{"creation-v1", a.Space, a.Member, operation, requestID})
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(key)
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(digest[:16]), nil
}
