// Package preflight identifies errors before a remote job has been sent.
// It has no SSH dependency, including in slim HTTP installations.
package preflight

import "errors"

var (
	ErrPlatform  = errors.New("unsupported executor platform or missing build bundle")
	ErrBootstrap = errors.New("remote executor could not be verified or started")
)

// Code exposes only fixed diagnostics, never SSH errors or host details.
func Code(err error) string {
	switch {
	case errors.Is(err, ErrPlatform):
		return "executor_platform"
	case errors.Is(err, ErrBootstrap):
		return "executor_start"
	default:
		return ""
	}
}
