package scripts

import (
	"encoding/json"
	"fmt"
	"strings"
)

// PropRecord is the script-visible part of one prop block, the record
// FUN_004213C0 resolves by name and FUN_004214A0 stores back (propowner
// FUN_0041EB30/FUN_0041EDC0, propdeg FUN_0041F2B0/FUN_0041F4C0, propvisible
// FUN_0041F910/FUN_0041F9B0, propvalue FUN_0041EC00/FUN_0041EE40).
type PropRecord struct {
	Name string
	// Owner is the 15-byte owner name, "none" by default.
	Owner string
	// Degree is propdeg's value, masked to a byte.
	Degree int16
	// Value is propvalue's number.
	Value   int32
	Visible bool
	View    string
	Set     string
	Star    string
	// AnchorX and AnchorY are record words 11 and 10, the anchor propxy sets
	// (FUN_0041FDF0). Only propxy's value form and the path A readers use them. The
	// native record has no third anchor word, so the anchor has no z.
	AnchorX, AnchorY int32
	// X, Y and Z are the live position, record words 13, 14 and 15. propxyz
	// (FUN_0041FBD0), propset and propstar (FUN_0041E9E0, FUN_0041EF60) and the ball
	// write-back (FUN_00410980) set them, propxyz's value form (FUN_0041FCD0) reads
	// them, and makeball (FUN_00410760) starts a ball from them.
	X, Y, Z int32
	Scale   int32
	ZClip   int32
	Speed   int32

	// Frame is the sequence cursor at record byte +0x24. FUN_00421B70 selects the
	// frame it points at and steps it once per pump, wrapping at the view's count;
	// see assets.NextFrameCursor. Its starting value for a new record is unverified.
	Frame int16

	// Projected is record word 9 being non-zero, which selects path B of the
	// projection (FUN_00421820): the live position, words 13 to 15. A zero word 9 is
	// path A, the anchor, words 10 and 11. propset (FUN_0041E9E0), propstar
	// (FUN_0041EF60), propxyz (FUN_0041FBD0) and the ball write-back (FUN_00410980,
	// before each of its stores) set 1 there. propxy (FUN_0041FDF0) stores 0, and
	// propis3d (FUN_0041FFD0) stores its argument. The port's new records start at 0,
	// which is path A. The shop record constructor FUN_00420370 can set word 9 to 1
	// when the record's set is the open set and its star resolves (FUN_0041B850 not
	// traced); the port does not build those records.
	Projected bool

	// Walker is record word 20. A negative value runs the unscaled walker and a
	// non-negative one the scaled walker (see PropPointRecord.Walker). The constructor
	// FUN_00420370 stores -1 (0xFFFF), and propis3d (FUN_0041FFD0) stores -1 when its
	// argument is zero and the word is non-negative. The frame pump stores the depth
	// here on path B (ProjectedPumpStep), and propxy resets a non-negative word to -1.
	Walker int16

	// Stamp is +0x2E, the version stamp. FUN_00420370 mints it when a shop's prop row is
	// built, and propinstance's copy gets a fresh one (FUN_0041E840). The table row holds
	// the same value (ScriptProps.stamps), and Get, Lookup, AddToTable and Restore keep the
	// two equal. Hittest reads it as the id of a prop hit (hitIdentity). Zero is unset.
	Stamp uint32 `json:"stamp,omitempty"`
}

// clearProjected is the word 9 store of propxy (FUN_0041FDF0), with the word 20 reset that
// the same function makes. The asm stores 0 to word 9, then compares word 20 with zero and
// stores 0xFFFF when it is not negative (MOV word ptr [ESP+0x40],0xFFFF after JL on the
// record copy at +0x28).
func (p *PropRecord) clearProjected() {
	p.Projected = false
	if p.Walker >= 0 {
		p.Walker = -1
	}
}

// UnmarshalJSON reads a saved record. A save written before Walker was stored has no
// such key, so the record starts at the constructor's -1 instead of zero, which would
// select the scaled walker.
func (r *PropRecord) UnmarshalJSON(data []byte) error {
	type stored PropRecord
	record := stored{Walker: -1}
	if err := json.Unmarshal(data, &record); err != nil {
		return err
	}
	*r = PropRecord(record)
	return nil
}

// AnchorWord is the packed anchor the propxy value form reads: word 10 is y in the low
// half and word 11 is x in the high half. FUN_0041FEE0 reads word 11 for selector 1,
// word 10 for selector 2, and both as one dword for selector 3.
func (p *PropRecord) AnchorWord() uint32 {
	return uint32(uint16(int16(p.AnchorY))) | uint32(uint16(int16(p.AnchorX)))<<16
}

// DrawPosition is where the world draw places the prop. FUN_00421820 reads the live
// position (words 13 to 15) for a projected record and the anchor (words 10 and 11) for
// an unprojected one. The anchor has no z, so an unprojected prop keeps the live z. The
// native path A draw is screen-anchored and does not read z, so that z is a port
// approximation, the same one the draw used before the split.
func (p *PropRecord) DrawPosition() [3]int16 {
	if p.Projected {
		return [3]int16{int16(p.X), int16(p.Y), int16(p.Z)}
	}
	return [3]int16{int16(p.AnchorX), int16(p.AnchorY), int16(p.Z)}
}

// ScriptProps holds the props scripts have touched, keyed case-insensitively.
type ScriptProps struct {
	props map[string]*PropRecord
	// PlayerBox is the player's hit box: [0] the z half-size, [1] the x and y
	// half-size (actorhitbox("player", z, xy)).
	PlayerBox [2]int16
	// table is the game's prop table in native order: each open shop's props in
	// list order, then the props propinstance adds. stamps runs alongside it, one
	// stamp per row (the +0x2E dword of each native row).
	table  []string
	stamps []uint32
	Balls  [16]PropBallJob
}

// AddToTable appends a prop row. The row gets a fresh stamp, as the native row does:
// FUN_00420370 for each shop row and FUN_0041E840 for propinstance's copy. A record the
// scripts already hold under the name takes the same stamp, since propinstance
// stores its copy before it appends the row.
func (t *ScriptProps) AddToTable(name string) {
	stamp := mintStamp()
	t.table = append(t.table, name)
	t.stamps = append(t.stamps, stamp)
	if record, ok := t.props[strings.ToLower(name)]; ok {
		record.Stamp = stamp
	}
}

// AddInstance adds a copy of the source prop under a new name, as propinstance does
// (FUN_0041E840): the copy takes the source's record and the new name, and gets a row.
func (t *ScriptProps) AddInstance(source, name string) {
	copied := *t.Get(source)
	copied.Name = name
	t.props[strings.ToLower(name)] = &copied
	t.AddToTable(name)
}

// RemoveFromTable deletes the first row named name the way FUN_00420630 does for a
// closing shop's rows: the last row is copied into the freed slot and the count drops.
func (t *ScriptProps) RemoveFromTable(name string) {
	index := t.rowIndex(name)
	if index < 0 {
		return
	}
	last := len(t.table) - 1
	t.table[index], t.stamps[index] = t.table[last], t.stamps[last]
	t.table, t.stamps = t.table[:last], t.stamps[:last]
}

// Delete removes a closed prop: its row, its record and its ball.
func (t *ScriptProps) Delete(name string) {
	t.StopBall(name)
	t.RemoveFromTable(name)
	delete(t.props, strings.ToLower(name))
}

// rowIndex is the first table row named name (case folded), or -1.
func (t *ScriptProps) rowIndex(name string) int {
	for index, entry := range t.table {
		if strings.EqualFold(entry, name) {
			return index
		}
	}
	return -1
}

// StampOf is the stamp of the named table row, false when the name is not in the table.
func (t *ScriptProps) StampOf(name string) (uint32, bool) {
	index := t.rowIndex(name)
	if index < 0 {
		return 0, false
	}
	return t.stamps[index], true
}

// ByStamp is FUN_00421D70: the first table row whose stamp is id, and its name. A zero
// id never matches, because zero is unset.
func (t *ScriptProps) ByStamp(id uint32) (string, bool) {
	if t == nil || id == 0 {
		return "", false
	}
	for index, stamp := range t.stamps {
		if stamp == id {
			return t.table[index], true
		}
	}
	return "", false
}

// TableCount is countprops: the number of props in the table.
func (t *ScriptProps) TableCount() int { return len(t.table) }

// TableName is indextoprop: the 1-based entry, false when it is out of range.
func (t *ScriptProps) TableName(index int) (string, bool) {
	if index < 1 || index > len(t.table) {
		return "", false
	}
	return t.table[index-1], true
}

// Lookup resolves a prop name the way FUN_004213C0 does: the name must be in the
// prop table, and the first match in table order is the record. Unlike Get it never
// creates a record, so a read by pointinprop leaves the store as it found it. A
// table name the scripts never touched reads as the native default record, which
// is hidden and has no view.
func (t *ScriptProps) Lookup(name string) (*PropRecord, bool) {
	index := t.rowIndex(name)
	if index < 0 {
		return nil, false
	}
	if prop, ok := t.props[strings.ToLower(name)]; ok {
		return prop, true
	}
	return &PropRecord{Name: name, Owner: "none", Scale: 1000, Walker: -1, Stamp: t.stamps[index]}, true
}

// PropBallJob is one ball slot, the 48-byte job FUN_00410760 builds: speeds
// (+0x04..+0x08), the gravity and bounce flags (+0x0A, +0x0C), the lifetime in
// passes (+0x0E) and the fine position (+0x12..+0x16) that is the prop's world
// position, with the cells at +0x18 and +0x1A.
type PropBallJob struct {
	Name     string
	Active   bool
	VX, VY   int16
	VZ       int16
	Gravity  bool
	Bounce   bool
	Lifetime int16
	X, Y, Z  int16
	CellX    int16
	CellY    int16
	// Pause is the pauseball count; the ball rests while it is above zero.
	Pause int16 `json:",omitempty"`
}

func NewScriptProps() *ScriptProps { return &ScriptProps{props: map[string]*PropRecord{}} }

// Get returns the named prop, creating it with native defaults on first use.
func (t *ScriptProps) Get(name string) *PropRecord {
	key := strings.ToLower(name)
	if prop, ok := t.props[key]; ok {
		return prop
	}
	prop := &PropRecord{Name: name, Owner: "none", Scale: 1000, Walker: -1}
	if stamp, ok := t.StampOf(name); ok {
		prop.Stamp = stamp
	}
	t.props[key] = prop
	return prop
}

// TableNames is the prop table's names in native order, the order FUN_004216F0 walks
// the rows in. Names is sorted by name and is not the table.
func (t *ScriptProps) TableNames() []string {
	return append([]string(nil), t.table...)
}

// Names lists the props in a stable order.
func (t *ScriptProps) Names() []string {
	names := make([]string, 0, len(t.props))
	for key := range t.props {
		names = append(names, key)
	}
	sortStrings(names)
	return names
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}

// propArgs evaluates the call's arguments and resolves the first as a prop
// name, in the order the native handlers do.
func (h *GameHost) propArgs(call *ScriptCall, count int) (*PropRecord, []ScriptValue, int, uint16, error) {
	args, consumed, status, err := call.Args()
	if err != nil || status != 0 {
		return nil, nil, 0, status, err
	}
	if len(args) != count {
		return nil, nil, 0, ScriptStatusMalformed, nil
	}
	if args[0].Kind != 3 {
		return nil, nil, 0, ScriptStatusWrongType, nil
	}
	if h.Props == nil {
		return nil, nil, 0, 0, fmt.Errorf("props are unavailable")
	}
	if !h.Props.Known(args[0].Text) {
		return nil, nil, 0, StatusNameNotFound, nil
	}
	return h.Props.Get(args[0].Text), args, consumed, 0, nil
}

// propReadArgs reads the count arguments of a prop statement or value the way the
// native readers do: FUN_00417070 for two (propset, propstar and the value forms of
// propxy and propxyz), FUN_00417100 for three (propxy) and FUN_004171C0 for four
// (propxyz). Each argument is evaluated in turn. A comma must follow each argument but
// the last, and it is checked before the next argument is read: 0x1C when it is
// missing. An argument that starts with a closing paren or a comma has no expression,
// so FUN_004220A0 reaches FUN_00422040 and returns 0x0E. That makes propxy() 0x0E.
//
// Nothing after the count-th argument is read here. The native dispatcher checks it
// after the handler has run (FUN_00424890, FUN_004137B0), so extra reports that the
// next token is not the closing paren, and the caller runs its work and then returns 2.
func (h *GameHost) propReadArgs(call *ScriptCall, count int) ([]ScriptValue, int, bool, uint16, error) {
	if call.Kind(call.Start+1) != opOpen {
		return nil, 0, false, ScriptStatusMalformed, nil
	}
	var args []ScriptValue
	position := call.Start + 2
	for index := 0; index < count; index++ {
		if index > 0 {
			if call.Kind(position) != opComma {
				return nil, 0, false, ScriptStatusMissingComma, nil
			}
			position++
		}
		if kind := call.Kind(position); kind == opClose || kind == opComma {
			return nil, 0, false, ScriptStatusWrongType, nil
		}
		record, used, status, err := call.Eval(position)
		if err != nil || status != 0 {
			return nil, 0, false, status, err
		}
		value, status, err := call.Interpreter.Value(record)
		if err != nil || status != 0 {
			return nil, 0, false, status, err
		}
		args = append(args, value)
		position += used
	}
	if call.Kind(position) == opClose {
		return args, position + 1 - call.Start, false, 0, nil
	}
	return args, position - call.Start, true, 0, nil
}

// propStatementArgs reads a prop setter's two arguments and checks the name the
// native way: the readers run first (0x1C for a missing comma, 0x0E for an empty
// argument), then the name must be a string (0x0E) and in the prop table (0x0A).
// Unlike Get it creates no record, so an unknown name leaves the store as it was.
// The caller checks its value and stores, and reports extra arguments as 2 after the
// store, since FUN_00424890 runs the handler before it checks the closing paren.
func (h *GameHost) propStatementArgs(call *ScriptCall) ([]ScriptValue, int, bool, uint16, error) {
	args, consumed, extra, status, err := h.propReadArgs(call, 2)
	if err != nil || status != 0 {
		return nil, 0, false, status, err
	}
	if h.Props == nil {
		return nil, 0, false, 0, fmt.Errorf("props are unavailable")
	}
	if args[0].Kind != 3 {
		return nil, 0, false, ScriptStatusWrongType, nil
	}
	if !h.Props.Known(args[0].Text) {
		return nil, 0, false, StatusNameNotFound, nil
	}
	return args, consumed, extra, 0, nil
}

// propCommand handles the prop setters. handled is false for other opcodes.
func (h *GameHost) propCommand(name string, call *ScriptCall) (consumed int, status uint16, handled bool, err error) {
	switch name {
	case "propset", "propstar":
		// FUN_0041E9E0 (propset) and FUN_0041EF60 (propstar) share these checks. The
		// reader parses both arguments first (0x1C), then the name must be a string
		// (0x0E) and in the prop table (0x0A, which creates no record). The value must
		// be a string (0x0E) of at most 15 bytes (0x1A). Then the ball stops, the value
		// goes into the set (propset) or the star (propstar), word 9 is set and the
		// record is written back. Extra arguments run all of that and return 2.
		args, consumed, extra, status, err := h.propReadArgs(call, 2)
		if err != nil || status != 0 {
			return 0, status, true, err
		}
		if h.Props == nil {
			return 0, 0, true, fmt.Errorf("props are unavailable")
		}
		if args[0].Kind != 3 {
			return 0, ScriptStatusWrongType, true, nil
		}
		if !h.Props.Known(args[0].Text) {
			return 0, StatusNameNotFound, true, nil
		}
		if args[1].Kind != 3 {
			return 0, ScriptStatusWrongType, true, nil
		}
		if status := nativeName(args[1].Text); status != 0 {
			return 0, status, true, nil
		}
		h.Props.StopBall(args[0].Text)
		prop := h.Props.Get(args[0].Text)
		if name == "propset" {
			prop.Set = args[1].Text
		} else {
			prop.Star = args[1].Text
		}
		prop.Projected = true
		// The record's set is compared with the open set (FUN_0042E5B0 against
		// DAT_00459A82). propset has just stored the new set, and propstar leaves the set
		// alone, so each compares the set it means. On a match the record's star is
		// resolved (FUN_0041B850) into words 13 to 15.
		if strings.EqualFold(prop.Set, h.currentSet()) && h.Env.ResolveStar != nil {
			if position, ok := h.Env.ResolveStar(prop.Set, prop.Star); ok {
				prop.X, prop.Y, prop.Z = int32(position[0]), int32(position[1]), int32(position[2])
			}
		}
		if extra {
			return consumed, ScriptStatusMalformed, true, nil
		}
		return consumed, 0, true, nil
	case "propowner":
		// FUN_0041EB30. The readers run first, then the name (0x0E, and 0x0A with no record
		// created), then the value must be a string (0x0E) of at most 15 bytes (0x1A). The
		// owner is copied into the record, which FUN_004214A0 stores. Extra arguments run
		// all of that and then return 2.
		args, consumed, extra, status, err := h.propStatementArgs(call)
		if err != nil || status != 0 {
			return 0, status, true, err
		}
		if args[1].Kind != 3 {
			return 0, ScriptStatusWrongType, true, nil
		}
		if status := nativeName(args[1].Text); status != 0 {
			return 0, status, true, nil
		}
		h.Props.Get(args[0].Text).Owner = args[1].Text
		if extra {
			return consumed, ScriptStatusMalformed, true, nil
		}
		return consumed, 0, true, nil
	case "propview":
		// FUN_0041F130. The readers run first, then the name (0x0E, and 0x0A with no record
		// created), then the value must be a string (0x0E) of at most 15 bytes (0x1A). The
		// native then tests the view against the prop's view list (FUN_00421D00, 0x0A when it
		// is absent). That list is not modelled, so any view name is accepted here. The
		// frame cursor at record +0x24 is cleared, the view string is copied into the record,
		// and FUN_004214A0 stores it. Extra arguments run all of that and then return 2.
		args, consumed, extra, status, err := h.propStatementArgs(call)
		if err != nil || status != 0 {
			return 0, status, true, err
		}
		if args[1].Kind != 3 {
			return 0, ScriptStatusWrongType, true, nil
		}
		if status := nativeName(args[1].Text); status != 0 {
			return 0, status, true, nil
		}
		prop := h.Props.Get(args[0].Text)
		// FUN_00421D00 searches the prop's view list; FUN_0041F130 returns 0x0A when the view is not in it.
		if h.Env.PropViewListed != nil {
			if listed, known := h.Env.PropViewListed(args[0].Text, args[1].Text); known && !listed {
				return 0, 0x0a, true, nil
			}
		}
		prop.View = args[1].Text
		prop.Frame = 0
		if extra {
			return consumed, ScriptStatusMalformed, true, nil
		}
		return consumed, 0, true, nil
	case "makeball":
		consumed, status, err := h.makeBall(call)
		return consumed, status, true, err
	case "sendtoprop":
		consumed, status, err := h.sendToProp(call)
		return consumed, status, true, err
	case "stopball":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return 0, status, true, err
		}
		if len(args) != 1 || args[0].Kind != 3 {
			return 0, ScriptStatusWrongType, true, nil
		}
		if status := nativeName(args[0].Text); status != 0 {
			return 0, status, true, nil
		}
		if h.Props == nil {
			return 0, 0, true, fmt.Errorf("props are unavailable")
		}
		h.Props.StopBall(args[0].Text)
		return consumed, 0, true, nil
	case "propdeg":
		// FUN_0041F2B0. The readers run first, then the name (0x0E, and 0x0A with no record
		// created), then the value must be a number (0x0E). The low byte of the number is
		// stored as a word in the record (AND AX,0xFF at record +0x18), then FUN_004214A0
		// stores the record. Extra arguments run all of that and then return 2.
		args, consumed, extra, status, err := h.propStatementArgs(call)
		if err != nil || status != 0 {
			return 0, status, true, err
		}
		if args[1].Kind != 4 {
			return 0, ScriptStatusWrongType, true, nil
		}
		h.Props.Get(args[0].Text).Degree = int16(args[1].Int & 0xff)
		if extra {
			return consumed, ScriptStatusMalformed, true, nil
		}
		return consumed, 0, true, nil
	case "propvalue":
		// FUN_0041EC00. The readers run first, then the name (0x0E, and 0x0A with no record
		// created), then the value must be a number (0x0E). The 32-bit number is stored in the
		// record (MOV dword at record +0x48), then FUN_004214A0 stores the record. Extra
		// arguments run all of that and then return 2.
		args, consumed, extra, status, err := h.propStatementArgs(call)
		if err != nil || status != 0 {
			return 0, status, true, err
		}
		if args[1].Kind != 4 {
			return 0, ScriptStatusWrongType, true, nil
		}
		h.Props.Get(args[0].Text).Value = args[1].Int
		if extra {
			return consumed, ScriptStatusMalformed, true, nil
		}
		return consumed, 0, true, nil
	case "propscale", "propzclip", "propspeed":
		prop, args, consumed, status, err := h.propArgs(call, 2)
		if err != nil || status != 0 {
			return 0, status, true, err
		}
		if args[1].Kind != 4 {
			return 0, ScriptStatusWrongType, true, nil
		}
		switch name {
		case "propscale":
			prop.Scale = args[1].Int
		case "propzclip":
			prop.ZClip = args[1].Int
		case "propspeed":
			prop.Speed = args[1].Int
		}
		return consumed, 0, true, nil
	case "propvisible":
		// FUN_0041F910. The readers run first, then the name (0x0E, and 0x0A with no record
		// created), then the value must be a boolean (0x0E, kind 2). The native copies the low
		// 16 bits of the value into the record's first word, then FUN_004214A0 stores the
		// record. The port keeps that word as a bool, so it records whether those 16 bits are
		// nonzero. Extra arguments run all of that and then return 2.
		args, consumed, extra, status, err := h.propStatementArgs(call)
		if err != nil || status != 0 {
			return 0, status, true, err
		}
		if args[1].Kind != 2 {
			return 0, ScriptStatusWrongType, true, nil
		}
		h.Props.Get(args[0].Text).Visible = uint16(args[1].Int) != 0
		if extra {
			return consumed, ScriptStatusMalformed, true, nil
		}
		return consumed, 0, true, nil
	case "propxyz":
		// FUN_0041FBD0. FUN_004171C0 reads four arguments (0x1C for a missing comma). The
		// name must be a string (0x0E) and in the prop table (0x0A, which creates no
		// record). Arguments 2 to 4 must be numbers (0x0E). The ball stops, words 13, 14
		// and 15 take the low halves of the three numbers, and word 9 is set. Extra
		// arguments run all of that and return 2.
		args, consumed, extra, status, err := h.propReadArgs(call, 4)
		if err != nil || status != 0 {
			return 0, status, true, err
		}
		if h.Props == nil {
			return 0, 0, true, fmt.Errorf("props are unavailable")
		}
		if args[0].Kind != 3 {
			return 0, ScriptStatusWrongType, true, nil
		}
		if !h.Props.Known(args[0].Text) {
			return 0, StatusNameNotFound, true, nil
		}
		for _, arg := range args[1:] {
			if arg.Kind != 4 {
				return 0, ScriptStatusWrongType, true, nil
			}
		}
		h.Props.StopBall(args[0].Text)
		prop := h.Props.Get(args[0].Text)
		prop.X, prop.Y, prop.Z = int32(int16(args[1].Int)), int32(int16(args[2].Int)), int32(int16(args[3].Int))
		prop.Projected = true
		if extra {
			return consumed, ScriptStatusMalformed, true, nil
		}
		return consumed, 0, true, nil
	case "propxy":
		// FUN_0041FDF0. FUN_00417100 reads three arguments, so propxy() is 0x0E. The name
		// must be a string (0x0E) and in the prop table (0x0A, no record created), then
		// the two coordinates must be numbers (0x0E). Extra arguments run all of that and
		// return 2.
		args, consumed, extra, status, err := h.propReadArgs(call, 3)
		if err != nil || status != 0 {
			return 0, status, true, err
		}
		if h.Props == nil {
			return 0, 0, true, fmt.Errorf("props are unavailable")
		}
		if args[0].Kind != 3 {
			return 0, ScriptStatusWrongType, true, nil
		}
		if !h.Props.Known(args[0].Text) {
			return 0, StatusNameNotFound, true, nil
		}
		for _, arg := range args[1:] {
			if arg.Kind != 4 {
				return 0, ScriptStatusWrongType, true, nil
			}
		}
		// FUN_0040F7D0 stops the prop's ball, a slot whose active word is cleared, and
		// the record is stored after that (FUN_004214A0). The statement stores the low
		// 16-bit word of each number (MOV word ptr): argument 2 goes to word 11 (x, the
		// high word of the anchor) and argument 3 to word 10 (y, the low word), and word
		// 9 is cleared, and a non-negative word 20 becomes -1 (FUN_0041FDF0). The live
		// position, words 13 to 15, is not written.
		h.Props.StopBall(args[0].Text)
		prop := h.Props.Get(args[0].Text)
		prop.AnchorX, prop.AnchorY = int32(int16(args[1].Int)), int32(int16(args[2].Int))
		prop.clearProjected()
		if extra {
			return consumed, ScriptStatusMalformed, true, nil
		}
		return consumed, 0, true, nil
	case "propdist":
		// FUN_0041F350, the propdist statement (opcode 16013 in the statement switch; the value
		// form is FUN_0041F400). FUN_00417070 reads the name and the number (0x1C for a missing
		// comma). The name must be a string in the prop table (0x0E, 0x0A), and the number a number
		// (0x0E, checked after the lookup). A path A record (word 9 zero) takes a negative number as
		// its walker word, word 20. Other records are stored back unchanged.
		args, consumed, extra, status, err := h.propReadArgs(call, 2)
		if err != nil || status != 0 {
			return 0, status, true, err
		}
		if h.Props == nil {
			return 0, 0, true, fmt.Errorf("props are unavailable")
		}
		if args[0].Kind != 3 {
			return 0, ScriptStatusWrongType, true, nil
		}
		if !h.Props.Known(args[0].Text) {
			return 0, StatusNameNotFound, true, nil
		}
		if args[1].Kind != 4 {
			return 0, ScriptStatusWrongType, true, nil
		}
		prop := h.Props.Get(args[0].Text)
		if !prop.Projected && args[1].Int < 0 {
			prop.Walker = int16(args[1].Int)
		}
		if extra {
			return consumed, ScriptStatusMalformed, true, nil
		}
		return consumed, 0, true, nil
	case "propis3d":
		// FUN_0041FFD0, the propis3d statement. FUN_00417070 reads the name and the
		// boolean (0x1C for a missing comma). The name must be a string (0x0E) and in the
		// prop table (0x0A, no record created), and the second argument must be a boolean
		// (0x0E, checked after the lookup). Its low word is stored in word 9 (Projected)
		// with no test of its value. When that word is zero and the walker (word 20) is
		// non-negative, the walker becomes -1. The record is then stored back, and no ball
		// is stopped (the native callees are FUN_00417070, FUN_00421FC0, FUN_004213C0 and
		// FUN_004214A0). Extra arguments run all of that and return 2.
		args, consumed, extra, status, err := h.propReadArgs(call, 2)
		if err != nil || status != 0 {
			return 0, status, true, err
		}
		if h.Props == nil {
			return 0, 0, true, fmt.Errorf("props are unavailable")
		}
		if args[0].Kind != 3 {
			return 0, ScriptStatusWrongType, true, nil
		}
		if !h.Props.Known(args[0].Text) {
			return 0, StatusNameNotFound, true, nil
		}
		if args[1].Kind != 2 {
			return 0, ScriptStatusWrongType, true, nil
		}
		low := uint16(args[1].Int)
		prop := h.Props.Get(args[0].Text)
		prop.Projected = low != 0
		if low == 0 && prop.Walker >= 0 {
			prop.Walker = -1
		}
		if extra {
			return consumed, ScriptStatusMalformed, true, nil
		}
		return consumed, 0, true, nil
	case "propinstance":
		// FUN_0041E840: propinstance(source, name) appends a copy of the source
		// prop under a new name of at most 15 characters, unless that name is
		// already a prop.
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return 0, status, true, err
		}
		if len(args) != 2 || args[0].Kind != 3 || args[1].Kind != 3 {
			return 0, ScriptStatusWrongType, true, nil
		}
		if len(args[1].Text) > 15 {
			return 0, 0x1a, true, nil
		}
		if h.Env.PropInstance == nil {
			return 0, 0, true, fmt.Errorf("%w: propinstance", ErrHostOpcodeUnimplemented)
		}
		status, added := h.Env.PropInstance(args[0].Text, args[1].Text)
		if status != 0 {
			return 0, status, true, nil
		}
		if added && h.Props != nil {
			copied := *h.Props.Get(args[0].Text)
			copied.Name = args[1].Text
			h.Props.props[strings.ToLower(args[1].Text)] = &copied
			h.Props.AddToTable(args[1].Text)
		}
		return consumed, 0, true, nil
	case "voicesound", "singlesound", "dualsound", "multiplesound":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return 0, status, true, err
		}
		if len(args) == 0 || args[0].Kind != 3 {
			return 0, ScriptStatusWrongType, true, nil
		}
		if name == "voicesound" && h.Env.Voice != nil {
			return consumed, 0, true, h.Env.Voice(args[0].Text)
		}
		if h.Env.Sound == nil {
			return 0, 0, true, fmt.Errorf("%w: %s has no audio output", ErrHostOpcodeUnimplemented, name)
		}
		return consumed, 0, true, h.Env.Sound(args[0].Text)
	}
	return 0, 0, false, nil
}

// propValue handles the prop getters.
func (h *GameHost) propValue(name string, call *ScriptCall) (Record, int, uint16, bool, error) {
	switch name {
	case "propowner", "propdeg", "propvalue", "propvisible", "propview", "propset", "propstar", "propscale", "propzclip", "propspeed":
		prop, _, consumed, status, err := h.propArgs(call, 1)
		if err != nil || status != 0 {
			return Record{}, 0, status, true, err
		}
		switch name {
		case "propowner", "propview", "propset", "propstar":
			text := map[string]string{"propowner": prop.Owner, "propview": prop.View, "propset": prop.Set, "propstar": prop.Star}[name]
			record, status, err := call.Interpreter.Record(ScriptValue{Kind: 3, Text: text})
			return record, consumed, status, true, err
		case "propvisible":
			return Record{Kind: 2, Data: boolWord(prop.Visible)}, consumed, 0, true, nil
		}
		number := map[string]int32{"propdeg": int32(prop.Degree), "propvalue": prop.Value, "propscale": prop.Scale, "propzclip": prop.ZClip, "propspeed": prop.Speed}[name]
		return Record{Kind: 4, Data: uint32(number)}, consumed, 0, true, nil
	case "propis3d":
		// FUN_00420080, the propis3d value. FUN_004220A0 reads the one name expression,
		// so a call with no argument is 0x0E. The name must be a string (0x0E) and in the
		// prop table (0x0A, no record created). The result is a type-2 boolean of word 9
		// (Projected), sign-extended by FUN_00420080's MOVSX. Extra arguments compute the
		// result and then return 2.
		args, consumed, extra, status, err := h.propReadArgs(call, 1)
		if err != nil || status != 0 {
			return Record{}, 0, status, true, err
		}
		if h.Props == nil {
			return Record{}, 0, 0, true, fmt.Errorf("props are unavailable")
		}
		if args[0].Kind != 3 {
			return Record{}, 0, ScriptStatusWrongType, true, nil
		}
		prop, found := h.Props.Lookup(args[0].Text)
		if !found {
			return Record{}, 0, StatusNameNotFound, true, nil
		}
		if extra {
			return Record{}, 0, ScriptStatusMalformed, true, nil
		}
		return Record{Kind: 2, Data: boolWord(prop.Projected)}, consumed, 0, true, nil
	case "propxy":
		// FUN_0041FEE0. FUN_00417070 reads the name and the selector, so a call with no
		// arguments is 0x0E. The name must be a string (0x0E) and in the prop table
		// (0x0A, no record created), and the selector must be a number (0x0E).
		args, consumed, extra, status, err := h.propReadArgs(call, 2)
		if err != nil || status != 0 {
			return Record{}, 0, status, true, err
		}
		if h.Props == nil {
			return Record{}, 0, 0, true, fmt.Errorf("props are unavailable")
		}
		if args[0].Kind != 3 {
			return Record{}, 0, ScriptStatusWrongType, true, nil
		}
		prop, found := h.Props.Lookup(args[0].Text)
		if !found {
			return Record{}, 0, StatusNameNotFound, true, nil
		}
		if args[1].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, true, nil
		}
		// The selector reads the anchor words the statement stored: word 10 is y (the
		// low half) and word 11 is x (the high half), so the packed value is x<<16|y.
		// Propxy (proptable.go, FUN_0041FEE0) applies the selector: 1 and 2 are the
		// sign-extended halves, 3 is the whole dword, and anything else is 0x0E.
		value, _, err := Propxy(prop.AnchorWord(), args[1].Int)
		if err != nil {
			return Record{}, 0, ScriptStatusWrongType, true, nil
		}
		if extra {
			return Record{}, 0, ScriptStatusMalformed, true, nil
		}
		return Record{Kind: 4, Data: uint32(value)}, consumed, 0, true, nil
	case "propxyz":
		// FUN_0041FCD0. FUN_00417070 reads the name and the selector (0x1C for a missing
		// comma). The name must be a string (0x0E) and in the prop table (0x0A, no record
		// created), and then the selector must be a number (0x0E). Selectors 1, 2 and 3
		// are words 13, 14 and 15, sign-extended, and selector 4 is words 13 and 14 as one
		// dword with word 13 high. Any other selector is 0x0E. Extra arguments compute the
		// value and then return 2.
		args, consumed, extra, status, err := h.propReadArgs(call, 2)
		if err != nil || status != 0 {
			return Record{}, 0, status, true, err
		}
		if h.Props == nil {
			return Record{}, 0, 0, true, fmt.Errorf("props are unavailable")
		}
		if args[0].Kind != 3 {
			return Record{}, 0, ScriptStatusWrongType, true, nil
		}
		prop, found := h.Props.Lookup(args[0].Text)
		if !found {
			return Record{}, 0, StatusNameNotFound, true, nil
		}
		if args[1].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, true, nil
		}
		var data uint32
		switch args[1].Int {
		case 1:
			data = uint32(int32(int16(prop.X)))
		case 2:
			data = uint32(int32(int16(prop.Y)))
		case 3:
			data = uint32(int32(int16(prop.Z)))
		case 4:
			data = uint32(uint16(int16(prop.X)))<<16 | uint32(uint16(int16(prop.Y)))
		default:
			return Record{}, 0, ScriptStatusWrongType, true, nil
		}
		if extra {
			return Record{}, 0, ScriptStatusMalformed, true, nil
		}
		return Record{Kind: 4, Data: data}, consumed, 0, true, nil
	}
	return Record{}, 0, 0, false, nil
}
func (t *ScriptProps) StopBall(name string) {
	for index := range t.Balls {
		if strings.EqualFold(name, "all") {
			t.Balls[index].Active = false
			continue
		}
		if t.Balls[index].Active && strings.EqualFold(t.Balls[index].Name, name) {
			t.Balls[index].Active = false
			return
		}
	}
}
func (h *GameHost) sendToProp(call *ScriptCall) (int, uint16, error) {
	if call.Kind(call.Start+1) != opOpen {
		return 0, ScriptStatusMalformed, nil
	}
	target, consumed, status, err := call.Eval(call.Start + 2)
	if err != nil || status != 0 {
		return 0, status, err
	}
	value, status, err := call.Interpreter.Value(target)
	if err != nil || status != 0 {
		return 0, status, err
	}
	if value.Kind != 3 {
		return 0, ScriptStatusWrongType, nil
	}
	if status := nativeName(value.Text); status != 0 {
		return 0, status, nil
	}
	message := call.Start + 2 + consumed
	if call.Kind(message) != opComma {
		return 0, ScriptStatusMissingComma, nil
	}
	message++
	if h.Env.PropScript == nil || h.Env.Program == nil {
		return 0, 0, fmt.Errorf("%w: sendtoprop has no prop script resolver", ErrHostOpcodeUnimplemented)
	}
	file, resource, shop, found := h.Env.PropScript(value.Text)
	if !found {
		return 0, 0x0a, nil
	}
	program, err := h.Env.Program(file, resource)
	if err != nil {
		return 0, 0, err
	}
	shared, me, status, err := h.shopScript(shop)
	if err != nil || status != 0 {
		return 0, status, err
	}
	chain := []ScriptFrame{{Program: program, Me: value.Text, Target: value.Text, Label: "Prop Script: "}, {Program: shared, Me: me, Target: value.Text, Label: "Shop Script: ", Last: true}}
	used, status, err := call.Interpreter.Call(chain, call.Chain, call.FrameIndex, call.Locals, call.Program, message)
	if err != nil || status != 0 {
		return 0, status, err
	}
	if call.Kind(message+used) != opClose {
		return 0, ScriptStatusMalformed, nil
	}
	return message + used + 1 - call.Start, 0, nil
}
