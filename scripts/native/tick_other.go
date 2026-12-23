//go:build !windows

package native

import (
	"time"
)

var nativeTickStart = time.Now()

var nativeTickBase = uint32(nativeTickStart.UnixMilli()) & nativeTickBaseMask

func NativeTickMilliseconds() uint32 {
	if ms, ok := virtualTickMilliseconds(); ok {
		return ms
	}
	return nativeTickBase + uint32(time.Since(nativeTickStart)/time.Millisecond)
}
