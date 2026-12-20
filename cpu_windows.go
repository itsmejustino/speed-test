//go:build windows

package main

import (
	"syscall"
	"time"
	"unsafe"
)

var procGetSystemTimes = syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemTimes")

// cpuTimes: processor time, all cores, since start-up: busy and total.
// GetSystemTimes counts idle time inside kernel time.
func cpuTimes() (busy, total time.Duration, ok bool) {
	var idle, kernel, user syscall.Filetime
	r, _, _ := procGetSystemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user)))
	if r == 0 {
		return 0, 0, false
	}
	ft := func(f syscall.Filetime) time.Duration {
		return time.Duration(uint64(f.HighDateTime)<<32|uint64(f.LowDateTime)) * 100
	}
	total = ft(kernel) + ft(user)
	return total - ft(idle), total, true
}
