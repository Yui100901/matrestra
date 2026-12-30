package main

import (
	"context"
	"crypto/rand"
	"errors"

	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

// A desktop form can supply just a Key. Keep only the business request
// reference, never the input, while an activation outcome is uncertain.
// The SDK still signs a fresh device message on every transport attempt.
type keyEntry struct {
	pending string
}

type activateFunc func(context.Context, device.Activation) (device.Activated, error)

func (e *keyEntry) submit(ctx context.Context, ref device.SoftwareRef, key, request string, activate activateFunc) (device.Activated, error) {
	in := device.Activation{SoftwareRef: ref, Key: key, RequestID: request}
	if request != "" {
		return activate(ctx, in)
	}
	if e.pending == "" {
		e.pending = rand.Text()
	}
	in.RequestID = e.pending
	out, err := activate(ctx, in)
	var denial terminal.Rejection
	if err == nil || errors.As(err, &denial) && denial.Code != device.Unavailable {
		e.pending = ""
	}
	return out, err
}
