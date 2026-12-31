//go:build !linux && !windows

package nodeagent

func uptimeSeconds() (int64, bool) { return 0, false }
func kernelVersion() string        { return "" }
