//go:build complete && !linux && !windows

package host

// An unavailable operating-system counter must not appear as zero usage.
func sampleProcess() (int64, int64, int64) { return -1, -1, -1 }
