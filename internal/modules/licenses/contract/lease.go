package contract

import (
	"errors"
	"time"
)

var ErrSeats = errors.New("concurrency limit reached")

const LeaseLifetime = 120 * time.Second

// A claim names one installation and its binding, never a device subject.
type Claim struct {
	InstallationID, ReleaseID, BindingID string
	BindingGeneration                    int64
}

type Lease struct {
	StartedAt, RefreshedAt, ExpiresAt, LicenseUntil, GraceUntil int64
	Local                                                       []LocalFeature
}
type LocalFeature struct {
	Key        string
	Capability int64
}
