package render

import (
	"math"
)

var nativeActorAtan = func() [512]uint8 {
	var table [512]uint8
	for index := range table {
		table[index] = uint8(math.Atan(float64(index)/512) * 256 / (2 * math.Pi))
	}
	return table
}()

func NativeActorHeadingToPoint(position, target [3]int16) int16 {
	return nativeActorBearing(int(target[0])-int(position[0]), int(target[1])-int(position[1]))
}

// NativeDirectionVector is FUN_00406B10 and FUN_00406B40: length along a bearing, from the Q14 tables.
func NativeDirectionVector(heading, length int16) (dx, dy int16) {
	sin, cos := NativeQ14Trig(heading)
	return int16(q14Shift(cos * int32(length))), int16(q14Shift(sin * int32(length)))
}

// nativeActorBearing is FUN_00411420 on the 256-unit circle: +x is 0, +y is 64, -x is 128 and
// -y is 192. FUN_004113F0 pushes the x delta first, so the callee's first parameter is the y delta.
func nativeActorBearing(dx, dy int) int16 {
	absX, absY := absInt(dx), absInt(dy)
	if dy == 0 {
		if dx < 0 {
			return 128
		}
		return 0
	}
	if dx == 0 {
		if dy < 0 {
			return 192
		}
		return 64
	}
	switch {
	case dx > 0 && dy > 0:
		if absX >= absY {
			return nativeActorAtanAngle(absY, absX)
		}
		return 64 - nativeActorAtanAngle(absX, absY)
	case dx < 0 && dy > 0:
		if absY >= absX {
			return 64 + nativeActorAtanAngle(absX, absY)
		}
		return 128 - nativeActorAtanAngle(absY, absX)
	case dx < 0 && dy < 0:
		if absX >= absY {
			return 128 + nativeActorAtanAngle(absY, absX)
		}
		return 192 - nativeActorAtanAngle(absX, absY)
	default:
		if absY >= absX {
			return 192 + nativeActorAtanAngle(absX, absY)
		}
		return 256 - nativeActorAtanAngle(absY, absX)
	}
}

func nativeActorAtanAngle(numerator, denominator int) int16 {
	if numerator <= 0 || denominator <= 0 {
		return 0
	}
	if numerator >= denominator {
		return 32
	}
	index := numerator * 512 / denominator
	if index > 511 {
		index = 511
	}
	return int16(nativeActorAtan[index])
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
