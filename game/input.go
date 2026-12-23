package game

import (
	"image"
	"strings"
	"sync"
)

const (
	eventMouseDown = 1 << (iota + 1)
	eventMouseUp
	eventKey
	eventKeyUp
	eventRepeat
)

const (
	eventLimit  = 16
	keyEscape   = "escape"
	keyEnter    = "enter"
	keyErase    = "backspace"
	keyDelete   = "delete"
	keyPageUp   = "pageup"
	keyPageDown = "pagedown"
	keyUp       = "uparrow"
	keyDown     = "downarrow"
	keyLeft     = "leftarrow"
	keyRight    = "rightarrow"
)

// event is one recorded press; modified marks Escape and the keys held with Control.
type event struct {
	kind     int
	point    uint32
	key      string
	modified bool
}

// input is what the player has done, filled by the window and read by the game.
type input struct {
	lock   sync.Mutex
	events []event
	point  uint32
	down   map[string]bool
}

func (in *input) push(e event) {
	in.lock.Lock()
	defer in.lock.Unlock()
	if e.kind == eventRepeat {
		for _, held := range in.events {
			if held == e {
				return
			}
		}
	}
	if len(in.events) < eventLimit {
		in.events = append(in.events, e)
	}
}

func (in *input) hold(name string, down bool) {
	in.lock.Lock()
	defer in.lock.Unlock()
	if in.down == nil {
		in.down = map[string]bool{}
	}
	in.down[name] = down
}

func (in *input) held(name string) bool {
	in.lock.Lock()
	defer in.lock.Unlock()
	return in.down[name]
}

func (in *input) leftDown() bool   { return in.held("left") }
func (in *input) escapeHeld() bool { return in.held(keyEscape) }

// move places the pointer, in play area coordinates.
func (in *input) move(point image.Point) {
	in.lock.Lock()
	in.point = pack(point)
	in.lock.Unlock()
}

func (in *input) pointer() uint32 {
	in.lock.Lock()
	defer in.lock.Unlock()
	return in.point
}

func (in *input) press(down bool) {
	in.hold("left", down)
	kind := eventMouseUp
	if down {
		kind = eventMouseDown
	}
	in.push(event{kind: kind, point: in.pointer()})
}

func (in *input) typeKey(key string, repeat, control bool) {
	kind := eventKey
	if repeat {
		kind = eventRepeat
	}
	in.push(event{kind: kind, key: key, modified: control || key == keyEscape})
}

// take removes the oldest event of the wanted kinds.
func (in *input) take(kinds int) (event, bool) {
	in.lock.Lock()
	defer in.lock.Unlock()
	for index, e := range in.events {
		if e.kind&kinds != 0 {
			in.events = append(in.events[:index:index], in.events[index+1:]...)
			return e, true
		}
	}
	return event{}, false
}

func (in *input) pending(kinds int) bool {
	in.lock.Lock()
	defer in.lock.Unlock()
	for _, e := range in.events {
		if e.kind&kinds != 0 {
			return true
		}
	}
	return false
}

func (in *input) flush() {
	in.lock.Lock()
	in.events = nil
	in.lock.Unlock()
}

// menuCommand names the menu entry a Control key picks.
func menuCommand(key string) string {
	switch {
	case len(key) == 1 && key >= "0" && key <= "9":
		return "volume " + key
	case strings.EqualFold(key, "q"):
		return "quit"
	}
	return ""
}

// skips reports the key that cuts a movie or a spoken line short.
func (e event) skips() bool { return e.kind == eventKey && e.modified }
