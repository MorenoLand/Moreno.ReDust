//go:build windows

package native

import (
	"syscall"
)

var nativeTickProc = syscall.NewLazyDLL("winmm.dll").NewProc("timeGetTime")

var nativeTickStart, _, _ = nativeTickProc.Call()

func NativeTickMilliseconds() uint32 {
	if ms, ok := virtualTickMilliseconds(); ok {
		return ms
	}
	tick, _, _ := nativeTickProc.Call()
	return uint32(nativeTickStart)&nativeTickBaseMask + uint32(tick) - uint32(nativeTickStart)
}
