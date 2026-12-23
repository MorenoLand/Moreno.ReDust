package scripts

import (
	"fmt"
	"strings"
)

// makeBall is makeball(name, speedX, speedY, speedZ, gravity, bounce, lifetime):
// FUN_00410760. Any ball already on the prop is cancelled first (FUN_0040F7D0),
// and a full table is status 8 (FUN_0040F660).
func (h *GameHost) makeBall(call *ScriptCall) (int, uint16, error) {
	args, consumed, status, err := call.Args()
	if err != nil || status != 0 {
		return 0, status, err
	}
	if len(args) != 7 || args[0].Kind != 3 {
		return 0, ScriptStatusMalformed, nil
	}
	for _, arg := range args[1:] {
		if arg.Kind != 4 {
			return 0, ScriptStatusWrongType, nil
		}
	}
	if h.Props == nil {
		return 0, 0, fmt.Errorf("props are unavailable")
	}
	name := args[0].Text
	if !h.Props.Known(name) {
		return 0, 0x0a, nil
	}
	h.Props.StopBall(name)
	slot := h.Props.freeBall()
	if slot == nil {
		return 0, 8, nil
	}
	prop := h.Props.Get(name)
	x, y, z := int16(prop.X), int16(prop.Y), int16(prop.Z)
	*slot = PropBallJob{
		Name:     name,
		Active:   true,
		VX:       int16(args[1].Int),
		VY:       int16(args[2].Int),
		VZ:       int16(args[3].Int),
		Gravity:  args[4].Int != 0,
		Bounce:   args[5].Int != 0,
		Lifetime: int16(args[6].Int),
		X:        x,
		Y:        y,
		Z:        z,
		CellX:    x >> 8,
		CellY:    y >> 8,
	}
	return consumed, 0, nil
}

// Known reports whether a prop is in the game's prop table.
func (t *ScriptProps) Known(name string) bool {
	for _, known := range t.table {
		if strings.EqualFold(known, name) {
			return true
		}
	}
	return false
}

// freeBall is the first slot FUN_0040F660 would fill, nil when all sixteen are used.
func (t *ScriptProps) freeBall() *PropBallJob {
	for index := range t.Balls {
		if !t.Balls[index].Active {
			return &t.Balls[index]
		}
	}
	return nil
}

// ActiveBallCount is countballs: the slots in use (FUN_004110B0).
func (t *ScriptProps) ActiveBallCount() int {
	count := 0
	for index := range t.Balls {
		if t.Balls[index].Active {
			count++
		}
	}
	return count
}

// ActiveBallName is indextoball: the name of the 1-based active ball, false when
// the index is outside 1 to the count (FUN_004110D0).
func (t *ScriptProps) ActiveBallName(index int) (string, bool) {
	if index < 1 || index > t.ActiveBallCount() {
		return "", false
	}
	for slot := range t.Balls {
		if !t.Balls[slot].Active {
			continue
		}
		index--
		if index == 0 {
			return t.Balls[slot].Name, true
		}
	}
	return "", false
}

// BallActive is isball: an active ball is on the named prop (FUN_0040F8F0).
func (t *ScriptProps) BallActive(name string) bool {
	for index := range t.Balls {
		if t.Balls[index].Active && strings.EqualFold(t.Balls[index].Name, name) {
			return true
		}
	}
	return false
}

// StepBalls runs one pass of every active ball, in slot order: FUN_00410980 is the
// second loop table FUN_0040F4E0 runs at the pump rate.
func (h *GameHost) StepBalls() (uint16, error) {
	if h.Props == nil {
		return 0, nil
	}
	for index := range h.Props.Balls {
		ball := &h.Props.Balls[index]
		if !ball.Active || ball.Pause != 0 {
			continue
		}
		if status, err := h.stepBall(ball); err != nil || status != 0 {
			return status, err
		}
	}
	return 0, nil
}

// stepBall is one pass of FUN_00410980 for a ball: the lifetime, the motion, the
// ground and cell tests, then the actor boxes and the player box.
func (h *GameHost) stepBall(ball *PropBallJob) (uint16, error) {
	ball.Lifetime--
	if ball.Lifetime < 0 {
		ball.Active = false
		return h.endBall(ball.Name, "frames")
	}
	oldX, oldY, oldZ := ball.X, ball.Y, ball.Z
	oldCellX, oldCellY := ball.CellX, ball.CellY
	ball.X += ball.VX
	ball.CellX = ball.X >> 8
	ball.Y += ball.VY
	ball.CellY = ball.Y >> 8
	ball.Z += ball.VZ
	if ball.Gravity {
		ball.VZ -= 2
	}
	if ball.Bounce {
		if ball.Z <= 0 {
			ball.Z = 0
			ball.VZ = -(ball.VZ / 2)
			if absInt16(ball.VZ) < 3 {
				ball.VZ = 0
			}
		}
		if h.ballBlocked(ball.CellX, ball.CellY) {
			if oldCellX != ball.CellX {
				ball.X = int16((int(oldCellX) + int(ball.CellX) + 1) * 128)
				ball.CellX = ball.X >> 8
				ball.VX = -(ball.VX / 2)
			}
			if oldCellY != ball.CellY {
				ball.Y = int16((int(oldCellY) + int(ball.CellY) + 1) * 128)
				ball.CellY = ball.Y >> 8
				ball.VY = -(ball.VY / 2)
			}
		}
	} else if ball.Z <= 0 || h.ballBlocked(ball.CellX, ball.CellY) {
		h.placeBall(ball)
		ball.Active = false
		return h.endBall(ball.Name, "building")
	}
	oldPos := [3]int32{int32(oldX), int32(oldY), int32(oldZ)}
	newPos := [3]int32{int32(ball.X), int32(ball.Y), int32(ball.Z)}
	if actor := h.ballMeetsActor(oldPos, newPos); actor != nil {
		h.placeBall(ball)
		ball.Active = false
		return h.endBall(ball.Name, actor.Name)
	}
	if h.ballMeetsPlayer(oldPos, newPos) {
		h.placeBall(ball)
		ball.Active = false
		return h.endBall(ball.Name, "player")
	}
	h.placeBall(ball)
	return 0, nil
}

// ballMeetsActor is the actor loop of FUN_00410980: the first actor in table order
// whose box FUN_00410E50 meets, or nil. The actors are the script actors; the set
// is DAT_00459A82, the current set, and nil when no set is reported.
func (h *GameHost) ballMeetsActor(old, new [3]int32) *ActorRecord {
	if h.Actors == nil || h.Env.CurrentSet == nil {
		return nil
	}
	set := h.Env.CurrentSet()
	for index := 1; index <= h.Actors.Count(); index++ {
		actor, ok := h.Actors.At(index)
		if ok && actorBoxMeets(actor, set, old, new) {
			return actor
		}
	}
	return nil
}

// actorBoxMeets is FUN_00410E50 for one actor. The actor must be visible (+0x00),
// placed (+0x12) and in the current set (+0x64, compared with FUN_0042E5B0), and
// both half-sizes must be at least 1: +0x50 on z and +0x52 on x and y. The box is
// centred on the actor's position (+0x1A, +0x1C, +0x1E). The walk from the old to
// the new position meets it when, on every axis, the two positions are not both
// on the same outer side of the box.
func actorBoxMeets(actor *ActorRecord, set string, old, new [3]int32) bool {
	if !actor.Visible || !actor.Placed || !strings.EqualFold(actor.Set, set) {
		return false
	}
	zHalf, xyHalf := int32(actor.HitboxWidth), int32(actor.HitboxSide)
	if zHalf < 1 || xyHalf < 1 {
		return false
	}
	center := [3]int32{int32(actor.Position[0]), int32(actor.Position[1]), int32(actor.Position[2])}
	size := [3]int32{xyHalf, xyHalf, zHalf}
	for axis := range center {
		low, high := center[axis]-size[axis], center[axis]+size[axis]
		if old[axis] < low && new[axis] < low || high < old[axis] && high < new[axis] {
			return false
		}
	}
	return true
}

// placeBall stores the ball's position in its prop, as FUN_004214A0 stores the
// prop record the step copies. FUN_00410980 sets record word 9 to 1 before each of its
// four stores, so the prop is projected and drawn from its live position (words 13 to
// 15). The anchor (words 10 and 11) is not written.
func (h *GameHost) placeBall(ball *PropBallJob) {
	prop := h.Props.Get(ball.Name)
	prop.X, prop.Y, prop.Z = int32(ball.X), int32(ball.Y), int32(ball.Z)
	prop.Projected = true
}

func (h *GameHost) ballBlocked(x, y int16) bool {
	return h.Env.BallBlocked != nil && h.Env.BallBlocked(int(x), int(y))
}

// ballMeetsPlayer is FUN_00410FB0: the segment from the ball's old to new position
// passes the player's box. No box, no hit (the test needs both half-sizes at least 1).
func (h *GameHost) ballMeetsPlayer(old, new [3]int32) bool {
	half := h.Props.PlayerBox
	if half[0] < 1 || half[1] < 1 || h.Env.PlayerCenter == nil {
		return false
	}
	cx, cy, cz := h.Env.PlayerCenter()
	center := [3]int32{cx, cy, cz}
	size := [3]int32{int32(half[1]), int32(half[1]), int32(half[0])}
	for axis := range center {
		low, high := center[axis]-size[axis], center[axis]+size[axis]
		if old[axis] < low && new[axis] < low || high < old[axis] && high < new[axis] {
			return false
		}
	}
	return true
}

func (h *GameHost) endBall(name, message string) (uint16, error) {
	if h.Env.EndBall == nil {
		return 0, fmt.Errorf("balls have no prop message sender")
	}
	return h.Env.EndBall(name, message)
}

func absInt16(value int16) int16 {
	if value < 0 {
		return -value
	}
	return value
}

// PauseBall raises or lowers the pause count of the named ball, or of every ball for "all".
func (t *ScriptProps) PauseBall(name string, pause bool) {
	for index := range t.Balls {
		ball := &t.Balls[index]
		if !ball.Active || !strings.EqualFold(name, "all") && !strings.EqualFold(name, ball.Name) {
			continue
		}
		ball.Pause = pauseAdjust(ball.Pause, pause)
		if !strings.EqualFold(name, "all") {
			return
		}
	}
}
