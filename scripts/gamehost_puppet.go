package scripts

import (
	"fmt"
	"strconv"
	"strings"
)

// wait gives the game time until ready reports true.
func (h *GameHost) wait(ready func() bool) error {
	for !ready() {
		h.Env.Idle()
	}
	return nil
}

func (h *GameHost) waitTicks(ticks int32) error {
	if ticks <= 0 || h.Env.Ticks == nil {
		return nil
	}
	until := h.Env.Ticks() + uint32(ticks)
	return h.wait(func() bool { return int32(h.Env.Ticks()-until) >= 0 })
}

// parseCoordinateStar is FUN_0041B960: a star written "x,y,z".
func parseCoordinateStar(star string) ([3]int16, bool) {
	parts := strings.Split(star, ",")
	if len(parts) != 3 {
		return [3]int16{}, false
	}
	var position [3]int16
	for index, part := range parts {
		value, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil {
			return [3]int16{}, false
		}
		position[index] = int16(value)
	}
	return position, true
}

// puppetCommand handles the conversation and pacing statements. handled is
// false for opcodes it does not own.
func (h *GameHost) puppetCommand(name string, call *ScriptCall) (consumed int, status uint16, handled bool, err error) {
	switch name {
	case "delay":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return 0, status, true, err
		}
		if len(args) != 1 || args[0].Kind != 4 {
			return 0, ScriptStatusWrongType, true, nil
		}
		return consumed, 0, true, h.waitTicks(args[0].Int)
	case "forceupdate":
		// FUN_00426200 runs one FUN_0040F4E0 pass.
		_, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return 0, status, true, err
		}
		status, err = h.Env.Pump()
		return consumed, status, true, err
	case "puppetparam":
		// FUN_00408DD0: puppetparam(index 1..8, value) stores a 16-bit
		// parameter; anything else is status 0x0E.
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return 0, status, true, err
		}
		if len(args) != 2 || args[0].Kind != 4 || args[1].Kind != 4 {
			return 0, ScriptStatusWrongType, true, nil
		}
		if args[0].Int < 1 || args[0].Int > 8 {
			return 0, ScriptStatusWrongType, true, nil
		}
		h.PuppetParams[args[0].Int-1] = int16(args[1].Int)
		return consumed, 0, true, nil
	case "puppetgrab":
		// FUN_00408700: the argument must be a boolean; it sets DAT_004599AC.
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return 0, status, true, err
		}
		if len(args) != 1 || args[0].Kind != 2 {
			return 0, ScriptStatusWrongType, true, nil
		}
		h.PuppetGrab = args[0].Int != 0
		return consumed, 0, true, nil
	case "puppetbase":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return 0, status, true, err
		}
		if len(args) != 1 || args[0].Kind != 3 {
			return 0, ScriptStatusWrongType, true, nil
		}
		h.PuppetBase = args[0].Text
		return consumed, 0, true, nil
	}
	return 0, 0, false, nil
}

// puppetValue handles the conversation value builtins.
func (h *GameHost) puppetValue(name string, call *ScriptCall) (Record, int, uint16, bool, error) {
	switch name {
	case "walkdest":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, true, err
		}
		if len(args) != 1 || args[0].Kind != 3 {
			return Record{}, 0, ScriptStatusWrongType, true, nil
		}
		destination := ""
		if actor, missing := h.Actors.Lookup(args[0].Text); missing == 0 && actor.Job != nil {
			destination = actor.Job.Target
		}
		record, status, err := call.Interpreter.Record(ScriptValue{Kind: 3, Text: destination})
		return record, consumed, status, true, err
	case "currentdeg":
		_, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, true, err
		}
		heading := int32(-1)
		if h.currentSet() != "" && h.Env.PlayerHeading != nil {
			heading = int32(h.Env.PlayerHeading())
		}
		return Record{Kind: 4, Data: uint32(heading)}, consumed, 0, true, nil
	case "calcvectx", "calcvecty":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, true, err
		}
		if len(args) != 2 || args[0].Kind != 4 || args[1].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, true, nil
		}
		if h.Env.Vector == nil {
			return Record{}, 0, 0, true, fmt.Errorf("%s has no vector function", name)
		}
		dx, dy := h.Env.Vector(int16(args[0].Int), int16(args[1].Int))
		value := dx
		if name == "calcvecty" {
			value = dy
		}
		return Record{Kind: 4, Data: uint32(int32(value))}, consumed, 0, true, nil
	case "puppetparam":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, true, err
		}
		if len(args) != 1 || args[0].Kind != 4 || args[0].Int < 1 || args[0].Int > 8 {
			return Record{}, 0, ScriptStatusWrongType, true, nil
		}
		return Record{Kind: 4, Data: uint32(int32(h.PuppetParams[args[0].Int-1]))}, consumed, 0, true, nil
	case "currentflat":
		// FUN_004125C0 has no 0x0B guard. With no stage open it copies the pool
		// string at DAT_0045D368, "none", into the result. Its status is whatever
		// FUN_00421F60 returns, which the no-stage path does not pin down (unverified,
		// reported as 0 here).
		_, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, true, err
		}
		name := PoolNameNone
		if h.stageIsOpen() {
			if h.Env.CurrentFlat == nil {
				return Record{}, 0, 0, true, fmt.Errorf("currentflat has no flat source")
			}
			name = h.Env.CurrentFlat()
		}
		record, status, err := call.Interpreter.Record(ScriptValue{Kind: 3, Text: name})
		return record, consumed, status, true, err
	case "currenttheme":
		// FUN_0040F130: currenttheme(2) is the playing theme's own name (FUN_0040F3D0)
		// and currenttheme(1) the name of the sound on the theme channel
		// (FUN_00434CF0), "None" when nothing plays; other selectors are not
		// implemented.
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, true, err
		}
		if len(args) != 1 || args[0].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, true, nil
		}
		if args[0].Int != 1 && args[0].Int != 2 {
			return Record{}, 0, 0, true, fmt.Errorf("%w: currenttheme(%d)", ErrHostOpcodeUnimplemented, args[0].Int)
		}
		name := "None"
		source := h.Env.Theme
		if args[0].Int == 2 && h.Env.ThemeName != nil {
			source = h.Env.ThemeName
		}
		if source != nil {
			if playing := source(); playing != "" {
				name = playing
			}
		}
		record, status, err := call.Interpreter.Record(ScriptValue{Kind: 3, Text: name})
		return record, consumed, status, true, err
	case "numtostring":
		// FUN_004164A0 -> FUN_0042E7D0: signed decimal.
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, true, err
		}
		if len(args) != 1 || args[0].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, true, nil
		}
		record, status, err := call.Interpreter.Record(ScriptValue{Kind: 3, Text: strconv.FormatInt(int64(args[0].Int), 10)})
		return record, consumed, status, true, err
	case "stringtonum":
		// FUN_00416420 -> FUN_0042EBC0: sscanf "%d", zero when nothing parses.
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, true, err
		}
		if len(args) != 1 || args[0].Kind != 3 {
			return Record{}, 0, ScriptStatusWrongType, true, nil
		}
		return Record{Kind: 4, Data: uint32(scanDecimal(args[0].Text))}, consumed, 0, true, nil
	}
	return Record{}, 0, 0, false, nil
}

// scanDecimal is sscanf("%d"): optional leading space and sign, then digits.
func scanDecimal(text string) int32 {
	text = strings.TrimLeft(text, " \t\r\n")
	end := 0
	if end < len(text) && (text[end] == '-' || text[end] == '+') {
		end++
	}
	digits := end
	for end < len(text) && text[end] >= '0' && text[end] <= '9' {
		end++
	}
	if end == digits {
		return 0
	}
	value, err := strconv.ParseInt(text[:end], 10, 64)
	if err != nil {
		return 0
	}
	return int32(value)
}
