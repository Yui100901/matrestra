package store

import (
	"context"
	"crypto/hkdf"
	"crypto/sha256"

	"github.com/Yui100901/matrestra/internal/platform/store/dbgen"
)

// Subkey only accepts the key bound to this instance. Call at composition
// time with a constant protocol and purpose, never with a request parameter.
func (db *DB) Subkey(ctx context.Context, master []byte, purpose string) ([]byte, error) {
	if len(master) != 32 || purpose == "" {
		return nil, ErrKey
	}
	if err := checkKey(ctx, db.reader, master); err != nil {
		return nil, err
	}
	instance, err := dbgen.New(db.reader).Instance(ctx)
	if err != nil {
		return nil, ErrIntegrity
	}
	return hkdf.Key(sha256.New, master, []byte(instance.InstanceID), "matrestra/v1/"+purpose, 32)
}
