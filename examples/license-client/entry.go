package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"

	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

// Remember at most one uncertain activation in this process. A request
// reference belongs to a specific installation, release and Key. Keep only
// the fingerprint of that Key, never the input or a serialized command.
type keyEntry struct {
	pending     string
	ref         device.SoftwareRef
	fingerprint [sha256.Size]byte
}

type activateFunc func(context.Context, device.Activation) (device.Activated, error)

func (e *keyEntry) submit(ctx context.Context, ref device.SoftwareRef, key, request string, activate activateFunc) (device.Activated, error) {
	in := device.Activation{SoftwareRef: ref, Key: key, RequestID: request}
	if request != "" {
		return activate(ctx, in)
	}
	fingerprint := sha256.Sum256([]byte(key))
	retry := e.pending != "" && e.ref == ref && e.fingerprint == fingerprint
	if retry {
		in.RequestID = e.pending
	} else {
		in.RequestID = rand.Text()
	}
	out, err := activate(ctx, in)
	var denial terminal.Rejection
	if err != nil && (!errors.As(err, &denial) || denial.Code == device.Unavailable) {
		*e = keyEntry{pending: in.RequestID, ref: ref, fingerprint: fingerprint}
	} else if err == nil || retry {
		// A rejected typo must not erase the original retry reference.
		*e = keyEntry{}
	}
	return out, err
}
