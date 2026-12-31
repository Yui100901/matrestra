package nodeagent

import (
	"fmt"
	"time"

	"golang.org/x/sys/windows"
)

func uptimeSeconds() (int64, bool) { return int64(windows.DurationSinceBoot() / time.Second), true }

func kernelVersion() string {
	v := windows.RtlGetVersion()
	return fmt.Sprintf("%d.%d.%d", v.MajorVersion, v.MinorVersion, v.BuildNumber)
}
