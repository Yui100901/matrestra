//go:build !linux && !windows

package metrics

import "errors"

func cpu() (counters, error) { return counters{}, errors.New("unsupported platform") }
func memory() Value          { return missing(nil) }
func disk() Value            { return missing(nil) }
