//go:build complete && windows

package host

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

func sampleProcess() (int64, int64, int64) {
	h := windows.CurrentProcess()
	var created, exited, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &created, &exited, &kernel, &user) != nil {
		return -1, -1, -1
	}
	ticks := func(v windows.Filetime) int64 { return int64(v.HighDateTime)<<32 | int64(v.LowDateTime) }
	cpu := (ticks(kernel) + ticks(user)) / 10
	// PROCESS_MEMORY_COUNTERS uses SIZE_T for the eight storage counters.
	var m struct {
		Size, Faults  uint32
		Peak, Working uintptr
		Other         [6]uintptr
	}
	m.Size = uint32(unsafe.Sizeof(m))
	var handles uint32
	ps := windows.NewLazySystemDLL("psapi.dll").NewProc("GetProcessMemoryInfo")
	count := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetProcessHandleCount")
	if ok, _, _ := ps.Call(uintptr(h), uintptr(unsafe.Pointer(&m)), uintptr(m.Size)); ok == 0 {
		return cpu, -1, -1
	}
	if ok, _, _ := count.Call(uintptr(h), uintptr(unsafe.Pointer(&handles))); ok == 0 {
		return cpu, int64(m.Working), -1
	}
	return cpu, int64(m.Working), int64(handles)
}
