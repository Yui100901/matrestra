// Package denial shares policy errors without linking the controller into remote executors.
package denial

import "errors"

var (
	ErrDenied   = errors.New("permission denied")
	ErrConflict = errors.New("stale revision or conflict")
	ErrInvalid  = errors.New("invalid input")
)
