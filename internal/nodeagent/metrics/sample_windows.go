package metrics

import (
	"golang.org/x/sys/windows"
	"unsafe"
)

var (
	kernel       = windows.NewLazySystemDLL("kernel32.dll")
	systemTimes  = kernel.NewProc("GetSystemTimes")
	memoryStatus = kernel.NewProc("GlobalMemoryStatusEx")
)

func cpu() (counters, error) {
	var idle, system, user uint64
	ok, _, err := systemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&system)), uintptr(unsafe.Pointer(&user)))
	if ok == 0 {
		return counters{}, err
	}
	// Kernel time already includes idle time.
	return counters{system + user, idle}, nil
}

func memory() Value {
	var status struct {
		Length, Load     uint32
		Total, Available uint64
		Remaining        [5]uint64
	}
	status.Length = uint32(unsafe.Sizeof(status))
	if ok, _, err := memoryStatus.Call(uintptr(unsafe.Pointer(&status))); ok == 0 {
		return missing(err)
	}
	return used(status.Total, status.Available)
}

func disk() Value {
	dir, err := windows.GetWindowsDirectory()
	if err != nil {
		return missing(err)
	}
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return missing(err)
	}
	var available, total, free uint64
	if err := windows.GetDiskFreeSpaceEx(path, &available, &total, &free); err != nil {
		return missing(err)
	}
	return used(total, free)
}
