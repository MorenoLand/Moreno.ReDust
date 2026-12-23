package render

// ScreenEffectKind names a strip transition that FUN_00407160 runs for a
// 24000-band keyword. The geometry below is the native's own: each step blits
// one strip (or, for irisclose and venetian, several strips) from the new frame
// into the screen, and the caller waits between steps.
//
// Rectangles use the word order that FUN_0042D120's BitBlt call reads: word 0
// is the top, word 1 the left, word 2 the bottom and word 3 the right. With the
// 512 by 384 playfield, the stage view is 512 wide and 384 high. This reading
// comes from the decompile and the playfield size; it is not checked against
// a native frame.
type ScreenEffectKind uint8

const (
	// ScreenWipeUp is wipeup, FUN_00407AF0: fifteen full-width bands from the
	// bottom edge upward, then the full stage.
	ScreenWipeUp ScreenEffectKind = iota + 1
	// ScreenWipeDown is wipedown, FUN_00407A30: fifteen full-width bands from
	// the top edge downward, then the full stage.
	ScreenWipeDown
	// ScreenScrollUp is scrollup, FUN_00407750: the top band of the new frame
	// fills the bottom of the screen, growing upward; then the full stage.
	ScreenScrollUp
	// ScreenScrollDown is scrolldown, FUN_00407690: the bottom band of the new
	// frame fills the top of the screen; then the full stage.
	ScreenScrollDown
	// ScreenScrollLeft is scrolleft, FUN_004078D0: the left band of the new
	// frame fills the right edge of the screen; then the full stage.
	ScreenScrollLeft
	// ScreenScrollRight is scrollright, FUN_00407810: the right band of the new
	// frame fills the left edge of the screen; then the full stage.
	ScreenScrollRight
	// ScreenVenetian is venetian, FUN_00407990: forty-nine offsets of two-row
	// slats, spaced forty-nine rows apart. Together the offsets cover every
	// row, so no full-stage draw follows.
	ScreenVenetian
	// ScreenIrisClose is irisclose, FUN_00407460: four edge strips (top,
	// bottom, left and right) move inward in six steps. The strips cover the
	// whole frame by the last step, so no full-stage draw follows.
	ScreenIrisClose
)
