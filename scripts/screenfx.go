package scripts

// Screen effect schedules for visualeffect (command 12009). FUN_00425D30
// validates the effect keyword and the duration, then FUN_00407160 runs the
// strip handler for the keyword. Each handler blits one strip, waits, and
// repeats; the schedule below is the number of waits and the ticks per wait.
//
// The keyword band is 24001..24014 (0x5DC1..0x5DCE). The handler table in
// FUN_00407160 is, in order: barndoorclose, barndooropen, irisclose,
// irisopen, scrolldown, scrollup, scrollright, scrolleft, venetian,
// wipedown, wipeup, wiperight, wipeleft, plain.

// screenEffectKeywords lists the 24001..24014 keywords by opcode, in the order
// of the FUN_00407160 switch.
var screenEffectKeywords = map[uint16]string{
	24001: "barndoorclose",
	24002: "barndooropen",
	24003: "irisclose",
	24004: "irisopen",
	24005: "scrolldown",
	24006: "scrollup",
	24007: "scrollright",
	24008: "scrolleft",
	24009: "venetian",
	24010: "wipedown",
	24011: "wipeup",
	24012: "wiperight",
	24013: "wipeleft",
	24014: "plain",
}

// ScreenEffectKeyword reports whether effect is one of the 24001..24014
// keywords. FUN_00425D30 answers 0x0E for any other operand.
func ScreenEffectKeyword(effect uint16) bool {
	_, ok := screenEffectKeywords[effect]
	return ok
}
