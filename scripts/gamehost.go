package scripts

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"

	"redust/assets"
)

// ErrHostOpcodeUnimplemented reports an opcode the game host has not been
// given native semantics for yet. It is an explicit evidence gap: the script
// call fails instead of guessing.
var ErrHostOpcodeUnimplemented = errors.New("script opcode is not implemented by the game host")

// GameHostEnv is what the host needs from the running game.
type GameHostEnv struct {
	// CurrentSet is DAT_00459A82, the open set's name; "" when none is open.
	CurrentSet func() string
	// SetRect reports whether a set is open (DAT_00459A24) and returns the set's
	// pointer rectangle DAT_00442340..46, which FUN_004057D0 builds when the set
	// opens. A nil hook means no set is open.
	SetRect func() (Rect, bool)
	// ResolveStar is FUN_0041B850: a named location in a set.
	ResolveStar func(set, star string) ([3]int16, bool)
	// Player and Camera are DAT_00459A6C and DAT_00459A78.
	Player func() [3]int16
	Camera func() [3]int16
	// Distance projects a placed actor or prop: its depth, or 32000 when it is not on screen.
	Distance func(owner any) (int32, error)
	// BallBlocked reports whether a ball at cell (x, y) meets a backdrop: the set's
	// view there has Flags set (FUN_00406B70 reads SetView.Flags at +8).
	BallBlocked func(x, y int) bool
	// PlayerCenter is the player's box centre: the cell centres and the camera
	// height (DAT_00459A6C, DAT_00459A6E, DAT_00459A70).
	PlayerCenter func() (x, y, z int32)
	// EndBall sends a prop endball(message) the way a loop callback is sent.
	EndBall func(name, message string) (uint16, error)
	// Frame is the frame() counter.
	Frame func() int32
	// ShiftKey reports whether a Shift key is down, the state FUN_0042EBA0 reads
	// as GetKeyState(VK_SHIFT) < 0 for shiftkey. optionkey has no hook: its native
	// callee always returns 0.
	ShiftKey func() bool
	// ControlDown reports whether a Control key is down, the state FUN_0042EB80
	// reads as GetKeyState(VK_CONTROL) < 0 for commandkey. Nil makes commandkey
	// report up (false), since the port has no keyboard source in that case.
	ControlDown func() bool
	// Heading is FUN_004113F0, the bearing from one point to another, in the
	// convention the renderer draws headings with.
	Heading func(from, to [3]int16) int16
	// Palette is the live screen palette and the open set's palette, which
	// mixclut blends. Nil makes mixclut a gap.
	Palette ScreenPaletteHost
	// FileExists reports whether a script file name is present in the asset
	// root. findfile answers from it: the reference probes eight prefixed
	// candidates on disk, and the port has one asset root in their place. Nil
	// makes findfile a gap.
	FileExists func(name string) bool
	// Program loads a script resource from a container.
	Program func(file string, resource uint32) (*Program, error)
	// Shop resolves an open shop's script (FUN_00421520).
	Shop func(name string) (file string, resource uint32, ok bool)
	// PropInstance registers an instance of a prop under a new name and returns
	// the status propinstance reports.
	PropInstance func(source, name string) (status uint16, added bool)
	// PropViewListed reports whether a view is in the view list of the definition
	// behind a prop, and whether that definition is known. propview returns 0x0A
	// for a view that is not listed (FUN_00421D00, called from FUN_0041F130).
	PropViewListed func(prop, view string) (listed, known bool)
	// Ticks is the native time-unit clock delay and the fades wait on.
	Ticks func() uint32
	// PlayerHeading is DAT_00459A6A; Vector is FUN_00406B10/FUN_00406B40.
	PlayerHeading func() int16
	Vector        func(heading, length int16) (dx, dy int16)
	// CastCount is DAT_004599E4, the number of casts in the cast table, which
	// countcasts returns.
	CastCount func() int
	// CastName is the Pascal name field of the table record at a zero-based
	// index, which indextocast returns; false when the index is out of range.
	CastName func(index int) (string, bool)
	// WarmRecords lists the records a warm-up statement walks for its target, in
	// the order the native walk visits them: actorwarm and propwarm give the
	// target's record, castwarm the actors of the cast, and shopwarm the props of
	// the shop. Each record names its cache and its block keys. Nil makes the
	// warm-ups unavailable.
	WarmRecords func(statement, name string) ([]assets.WarmRecord, error)
	// Theme is the first segment's name of the playing theme (currenttheme(1)), "" when none.
	Theme func() string
	// ThemeName is the playing theme's own name (currenttheme(2)).
	ThemeName func() string
	// ThemeVolume is themevol's effect (FUN_0040E9E0): level 0..255 for every
	// track of the named theme. Nil leaves the volume alone.
	ThemeVolume func(name string, level int)
	// SoundVolume is soundvol's effect on a named sound; nil leaves it alone.
	SoundVolume func(name string, level int)
	// HaltTheme and PlayTheme are halttheme (FUN_0040E8B0) and playtheme
	// (FUN_0040E6F0, which starts a named theme that has tracks).
	HaltTheme func()
	// ActionFrame is actionframe(n) (FUN_00415840): whether the last movie
	// latched action marker n (1 or 2). ok is false for an index the port does
	// not track.
	ActionFrame func(n int) (latched, ok bool)
	// Instanced is told when actorinstance adds an actor, so the caller can
	// give it the source's cast data.
	Instanced func(source, name string)
	// Diagnose receives debug notes about script calls that failed.
	Diagnose func(message string)
	// SceneAtCell and SceneBuild are rowcoltoscene and scenebuild: the view at
	// a (row, column) and a view's building flag.
	SceneAtCell func(row, col int16) (name string, found bool)
	SceneBuild  func(name string) (building, found bool)
	// SceneCell is the cell centre of a named scene in the open set.
	SceneCell func(name string) (x, y int16, found bool)
	// ResolvePath is FUN_0041BA70: the stored path a walk to the star takes
	// from the actor's current star ("resume" joins any path ending there at
	// the actor's position), or false when the set has none.
	ResolvePath func(set, star, actorStar string, position [3]int16) (*assets.Path, bool)

	// SetSize is the open set's metadata words that setwidth (offset 0x26,
	// FUN_0041B450) and setheight (offset 0x28, FUN_0041B4A0) read. open is
	// false when no set is loaded.
	SetSize func() (width, height int16, open bool)
	// CursorVisible receives the cursor's visibility after showcursor or
	// hidecursor changes the display count. Nil leaves the cursor alone.
	CursorVisible func(visible bool)
	// DrawString receives each drawstring call that passes the native checks
	// (FUN_00425A00). The native TextOutA draws onto the DC, so the host draws the
	// text on the frame it currently owns. Nil leaves drawstring unimplemented.
	DrawString func(draw TextDraw) error
	// CurrentFlat is the open flat's name (FUN_004125C0).
	CurrentFlat func() string
	// FlatCount is the open stage's flat count (the dword at +0x834 of its block,
	// FUN_00411FC0). The bool is false when no stage is open.
	FlatCount func() (int, bool)
	// FlatName is the open stage's 0-based flat name (record +0x0C, FUN_00412010).
	// The bool is false when the index is outside the table.
	FlatName func(index int) (string, bool)
	// FlatIndex resolves a flat name to its 0-based index in the open stage (FUN_00413590,
	// via FUN_00413530). The bool is false when no flat has the name.
	FlatIndex func(name string) (int, bool)
	// FlatButtonCount is a flat's button count, dword 0 of its button resource
	// (FUN_00412110). FlatButtonName is a button's name, row +0x10 (FUN_00412210).
	FlatButtonCount func(flat int) (int, error)
	FlatButtonName  func(flat, index int) (string, error)
	// SceneCount is the open set's scene count (dword at +0x1C0C, FUN_0041B4F0). The
	// bool is false when no set is open.
	SceneCount func() (int, bool)
	// SceneName is the open set's 0-based scene name (row +0x0C, FUN_0041B540).
	SceneName func(index int) (string, bool)
	// SceneFloor is the word at +0x0A of the open set's view row with the name, the
	// row FUN_0041B7C0 copies (32-byte rows from +0x1C10, name at +0x0C). scenefloor
	// returns it as a number. found is false when no view has the name. Nil makes
	// scenefloor a gap.
	SceneFloor func(name string) (word int16, found bool)
	// Tracks is the open track files and sound channels.
	Tracks TrackHost
	// StageOpen reports whether a stage is open (DAT_00459A00). pointinbutton
	// returns 0x0B without one, before it evaluates its arguments.
	StageOpen func() bool
	// StageName is the open stage's name, DAT_00459A14: the header's Pascal name at
	// 0x824, copied by FUN_00411900. FUN_00413230 gives the stage frame it as Me and
	// Target. Nil makes the openstage frame use "stage".
	StageName func() string
	// FlatButtons is the button block of the named flat in the open stage
	// (FUN_00413530 by name, then the block the flat's record names). found is
	// false for a flat the stage does not have.
	FlatButtons func(flat string) (buttons []SceneButton, found bool, err error)
	// Log receives diagnostics when non-nil.
	Log func(format string, args ...any)
	// Idle lets the clock, the input and the picture move on while a statement waits.
	Idle func()
	// Pump runs one pass of the world: walks, balls, loops and one picture.
	Pump func() (uint16, error)
	// Dialogs shows the boxes notedialog and questiondialog raise; the script
	// waits in them until the player closes one.
	Dialogs DialogPresenter
	// CacheCounts is the open resource files, then their used and unused cached entries.
	CacheCounts func() (nodes, referenced, unreferenced int)
	// PropShop names the shop a prop came from.
	PropShop func(name string) string
	// PuppetScripts lists the open conversation's scripts; open is false without one.
	PuppetScripts func() (names []string, open bool)
}

// GameHost executes script commands against the actor table, the loop
// scheduler and the running game.
type GameHost struct {
	Env    GameHostEnv
	Actors *ScriptActors
	Loops  *LoopScheduler
	Random *NativeRandom
	// Shops are the shop files open for the whole game, in openshopfile order
	// (FUN_00420110 appends each record). BOOTFILE opens house.prp, then inven.prp.
	Shops []string
	// FrameInterval is DAT_004599CE, the native pump interval in 60-unit ticks
	// (FUN_0042B700). BOOTFILE's framerate(3) sets it to 3, and the framerate statement
	// (FUN_00426190) replaces it, clamped to 0..60.
	FrameInterval int32
	// PuppetGrab and PuppetBase are DAT_004599AC and the puppetbase name.
	PuppetGrab bool
	// PuppetParams are puppetparam's eight 16-bit slots (DAT_0045999C..AA).
	PuppetParams [8]int16
	PuppetBase   string
	// KeyAborts is DAT_00459996, the keyaborts flag. keyaborts(bool) stores the
	// low word of its argument and keyaborts() reads it back sign-extended.
	KeyAborts int16
	// StageVisible is DAT_00459A02, the word stagevisible 16008 writes. hittest
	// reads it for the stage branch.
	StageVisible int16
	// context holds the result slot DAT_00459720 (ResultBuffer) that the result
	// statement and value and the hittest value share.
	context ScriptContextState
	// Props is the prop table scripts read and write; the game keeps its own
	// copies of owner and degree in step around script runs.
	Props *ScriptProps
	// cursorCount is the Win32 display count that showcursor and hidecursor
	// move; the cursor shows at zero or more.
	cursorCount int
}

// setRect reads the set gate and the pointer rectangle through the host hook.
func (h *GameHost) setRect() (Rect, bool) {
	if h.Env.SetRect == nil {
		return Rect{}, false
	}
	return h.Env.SetRect()
}

func (h *GameHost) logf(format string, args ...any) {
	if h.Env.Log != nil {
		h.Env.Log(format, args...)
	}
}

func (h *GameHost) currentSet() string {
	if h.Env.CurrentSet == nil {
		return ""
	}
	return h.Env.CurrentSet()
}

func opcodeName(call *ScriptCall) string {
	return CommandHandlerName(call.Program.Records[call.Start].Kind)
}

// stageIsOpen is the open-stage gate, DAT_00459A00, that the stage statements and
// readers test first. A nil StageOpen hook reports closed, the convention
// stagevisible already uses: a host that does not wire the stage cannot show one.
func (h *GameHost) stageIsOpen() bool {
	return h.Env.StageOpen != nil && h.Env.StageOpen()
}

// openFlats is the open stage's flat count. The bool is false when no stage is
// open, which FUN_00411FC0 and FUN_00412010 test before anything else. The gate is
// checked here as well as in the hook, so a closed stage never reports its flats.
func (h *GameHost) openFlats() (int, bool) {
	if !h.stageIsOpen() || h.Env.FlatCount == nil || h.Env.FlatName == nil {
		return 0, false
	}
	return h.Env.FlatCount()
}

// openScenes is the open set's scene count. The bool is false when no set is open,
// which FUN_0041B4F0 and FUN_0041B540 test first (status 0x28).
func (h *GameHost) openScenes() (int, bool) {
	if h.Env.SceneCount == nil || h.Env.SceneName == nil {
		return 0, false
	}
	return h.Env.SceneCount()
}

func (h *GameHost) gap(call *ScriptCall) error {
	return fmt.Errorf("%w: %s (%d)", ErrHostOpcodeUnimplemented, opcodeName(call), call.Program.Records[call.Start].Kind)
}

// actorArgs evaluates the arguments and resolves the first as an actor,
// in the order the native handlers do: evaluate, convert the name, resolve.
func (h *GameHost) actorArgs(call *ScriptCall, count int) (*ActorRecord, []ScriptValue, int, uint16, error) {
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
	actor, status := h.Actors.Lookup(args[0].Text)
	if status != 0 {
		if h.Env.Diagnose != nil {
			h.Env.Diagnose(fmt.Sprintf("unknown actor %q (status %#x)", args[0].Text, status))
		}
		return nil, nil, 0, status, nil
	}
	return actor, args, consumed, 0, nil
}

// placeAtStar re-resolves the actor's star when its set is the open one, as
// actorset/actorstar do through FUN_0041B850.
func (h *GameHost) placeAtStar(actor *ActorRecord) {
	if h.Env.ResolveStar == nil || !strings.EqualFold(actor.Set, h.currentSet()) {
		return
	}
	if position, ok := h.Env.ResolveStar(actor.Set, actor.Star); ok {
		actor.Position = position
	}
}

// stopJobs is FUN_0040F6A0: "all" cancels every job.
func (h *GameHost) stopJobs(name string) {
	if strings.EqualFold(name, "all") {
		h.Actors.StopAllJobs()
	} else if actor, status := h.Actors.Lookup(name); status == 0 {
		h.Actors.StopJob(actor)
	}
}

// Command implements ScriptHost.
func (h *GameHost) Command(call *ScriptCall) (int, uint16, error) {
	consumed, status, err := h.command(call)
	if status != 0 && h.Env.Diagnose != nil {
		h.Env.Diagnose(fmt.Sprintf("%s returned status %#x", opcodeName(call), status))
	}
	return consumed, status, err
}

func (h *GameHost) command(call *ScriptCall) (int, uint16, error) {
	name := opcodeName(call)
	switch name {
	case "path":
		return h.pathStatement(call)
	case "result":
		return h.resultStatement(call)
	case "notedialog":
		return h.noteDialog(call)
	case "menuvisible":
		// FUN_004259A0 takes one boolean (0x0E otherwise). Its true and false paths call
		// FUN_0042D9F0 and FUN_0042DA00, which are empty, so the command changes nothing.
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return 0, status, err
		}
		if len(args) != 1 || args[0].Kind != 2 {
			return 0, ScriptStatusWrongType, nil
		}
		return consumed, 0, nil
	case "framerate":
		// FUN_00426190: one numeric argument (0x0E otherwise) sets DAT_004599CE, clamped to
		// 0..60. The native pump waits on it between renders (FUN_00406920).
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return 0, status, err
		}
		if len(args) != 1 || args[0].Kind != ValueTypeNumeric {
			return 0, ScriptStatusWrongType, nil
		}
		interval := args[0].Int
		if interval < 0 {
			interval = 0
		}
		if interval > 60 {
			interval = 60
		}
		h.FrameInterval = interval
		return consumed, 0, nil
	case "actorvisible":
		actor, args, consumed, status, err := h.actorArgs(call, 2)
		if err != nil || status != 0 {
			return 0, status, err
		}
		if args[1].Kind != 2 {
			return 0, ScriptStatusWrongType, nil
		}
		actor.Visible = args[1].Int != 0
		return consumed, 0, nil
	case "actorset", "actorstar", "actorpose", "actorowner":
		actor, args, consumed, status, err := h.actorArgs(call, 2)
		if err != nil || status != 0 {
			return 0, status, err
		}
		if args[1].Kind != 3 {
			return 0, ScriptStatusWrongType, nil
		}
		if status := nativeName(args[1].Text); status != 0 {
			return 0, status, nil
		}
		switch name {
		case "actorset":
			h.stopJobs(actor.Name)
			actor.Set = args[1].Text
			h.placeAtStar(actor)
			actor.Placed = true
		case "actorstar":
			h.stopJobs(actor.Name)
			actor.Star = args[1].Text
			h.placeAtStar(actor)
			actor.Placed = true
		case "actorpose":
			if !actor.HasPose(args[1].Text) {
				if h.Env.Diagnose != nil {
					h.Env.Diagnose(fmt.Sprintf("actor %q has no pose %q (poses %v)", actor.Name, args[1].Text, actor.Poses))
				}
				return 0, 0x0a, nil
			}
			actor.Pose, actor.Frame = args[1].Text, 0
		case "actorowner":
			actor.Owner = args[1].Text
		}
		return consumed, 0, nil
	case "actordeg", "actorspeed", "actorscale", "actorturn", "actorzclip", "actorvalue":
		actor, args, consumed, status, err := h.actorArgs(call, 2)
		if err != nil || status != 0 {
			return 0, status, err
		}
		if args[1].Kind != 4 {
			return 0, ScriptStatusWrongType, nil
		}
		value := args[1].Int
		switch name {
		case "actordeg":
			actor.Heading = int16(value & 0xff)
		case "actorspeed":
			speed := int16(value)
			if speed < 1 {
				speed = 1
			}
			if speed > 0x100 {
				speed = 0x100
			}
			actor.Speed = speed
		case "actorscale":
			if value < 0 {
				value = 0
			}
			actor.Scale = value
		case "actorturn":
			if value < 1 {
				value = 1
			}
			actor.TurnRate = int16(value)
		case "actorzclip":
			actor.ZClip = int16(value)
		case "actorvalue":
			actor.Value = value
		}
		return consumed, 0, nil
	case "actorhitbox":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return 0, status, err
		}
		if len(args) != 3 || args[0].Kind != 3 {
			return 0, ScriptStatusMalformed, nil
		}
		if args[1].Kind != 4 || args[2].Kind != 4 {
			return 0, ScriptStatusWrongType, nil
		}
		if strings.EqualFold(args[0].Text, "player") {
			// The player's box is DAT_00459A28 (z) and DAT_00459A2A (x and y).
			if h.Props != nil {
				h.Props.PlayerBox = [2]int16{int16(args[1].Int), int16(args[2].Int)}
			}
			return consumed, 0, nil
		}
		actor, status := h.Actors.Lookup(args[0].Text)
		if status != 0 {
			return 0, status, nil
		}
		// FUN_0040BC40 stores the first number at +0x50 and the second at +0x52
		// (the second is in the disassembly only).
		actor.HitboxWidth = int16(args[1].Int)
		actor.HitboxSide = int16(args[2].Int)
		return consumed, 0, nil
	case "actordist":
		// FUN_0040AFC0, the actordist statement (the value form is FUN_0040B070). FUN_00417070
		// reads the name and the number (0x1C for a missing comma). The name must be a string in
		// the actor table (0x0E, 0x0A) and the number a number (0x0E, checked after the lookup).
		// An unplaced actor (word 9 zero) takes a negative number as its depth, word 21. The
		// record is then stored back. A placed actor is stored unchanged.
		actor, args, consumed, status, err := h.actorArgs(call, 2)
		if err != nil || status != 0 {
			return 0, status, err
		}
		if args[1].Kind != 4 {
			return 0, ScriptStatusWrongType, nil
		}
		if !actor.Placed && args[1].Int < 0 {
			actor.Depth = int16(args[1].Int)
		}
		return consumed, 0, nil
	case "actorxy":
		// FUN_0040BA60: a name and two numbers (0x0E otherwise). The actor's jobs stop, its
		// two anchor words take x and y, word 9 (placed) is cleared, and a depth of 0 or
		// more is set to -1, as the native clamp does (FUN_0040D800 writes the record back).
		actor, args, consumed, status, err := h.actorArgs(call, 3)
		if err != nil || status != 0 {
			return 0, status, err
		}
		if args[1].Kind != 4 || args[2].Kind != 4 {
			return 0, ScriptStatusWrongType, nil
		}
		h.stopJobs(actor.Name)
		actor.AnchorX, actor.AnchorY = int16(args[1].Int), int16(args[2].Int)
		actor.Placed = false
		if actor.Depth >= 0 {
			actor.Depth = -1
		}
		return consumed, 0, nil
	case "actoris3d":
		// FUN_0040BE60: a name and a boolean (0x0E otherwise). Only false changes the actor:
		// a depth of 0 or more becomes -1. True leaves it alone.
		actor, args, consumed, status, err := h.actorArgs(call, 2)
		if err != nil || status != 0 {
			return 0, status, err
		}
		if args[1].Kind != 2 {
			return 0, ScriptStatusWrongType, nil
		}
		if args[1].Int == 0 && actor.Depth >= 0 {
			actor.Depth = -1
		}
		return consumed, 0, nil
	case "actorxyz":
		actor, args, consumed, status, err := h.actorArgs(call, 4)
		if err != nil || status != 0 {
			return 0, status, err
		}
		for _, arg := range args[1:] {
			if arg.Kind != 4 {
				return 0, ScriptStatusWrongType, nil
			}
		}
		h.stopJobs(actor.Name)
		actor.Position = [3]int16{int16(args[1].Int), int16(args[2].Int), int16(args[3].Int)}
		actor.Placed = true
		return consumed, 0, nil
	case "variable":
		// FUN_00426900: variable(name, value) assigns the variable the string
		// names, looked up in the locals and then the globals.
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return 0, status, err
		}
		if len(args) != 2 || args[0].Kind != 3 {
			return 0, ScriptStatusWrongType, nil
		}
		table, id, status, err := call.Interpreter.variableByName(call.Locals, args[0].Text)
		if err != nil || status != 0 {
			return 0, status, err
		}
		record, status, err := call.Interpreter.Record(args[1])
		if err != nil || status != 0 {
			return 0, status, err
		}
		var encoded ExpressionValue
		binary.LittleEndian.PutUint16(encoded[:2], record.Kind)
		binary.LittleEndian.PutUint32(encoded[2:6], record.Data)
		status, err = table.WriteValue(id, encoded, call.Interpreter.Strings)
		if err != nil || status != 0 {
			return 0, status, err
		}
		return consumed, 0, nil
	case "actorinstance":
		// FUN_0040A860: a new actor that starts as a copy of the source's
		// record; an existing name is left alone.
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return 0, status, err
		}
		if len(args) != 2 || args[0].Kind != 3 || args[1].Kind != 3 {
			return 0, ScriptStatusWrongType, nil
		}
		source, status := h.Actors.Lookup(args[0].Text)
		if status != 0 {
			return 0, status, nil
		}
		if len(args[1].Text) > 15 {
			return 0, 0x1a, nil
		}
		if _, exists := h.Actors.Lookup(args[1].Text); exists != 0 {
			copied := *source
			copied.Name, copied.Job = args[1].Text, nil
			// FUN_0040A860 stores a fresh stamp at the copy's +0x30 before the row is
			// appended, so the copy never shares its source's stamp.
			copied.Stamp = mintStamp()
			h.Actors.Add(&copied)
			if h.Env.Instanced != nil {
				h.Env.Instanced(source.Name, copied.Name)
			}
		}
		return consumed, 0, nil
	case "makeloop":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return 0, status, err
		}
		if len(args) != 4 || args[0].Kind != 3 || args[1].Kind != 3 || args[2].Kind != 3 {
			return 0, ScriptStatusMalformed, nil
		}
		kind, ok := LoopKindByName(args[0].Text)
		if !ok {
			return 0, 0x0a, nil
		}
		if nativeName(args[1].Text) != 0 || nativeName(args[2].Text) != 0 {
			return 0, 0x1a, nil
		}
		if args[3].Kind != 4 {
			return 0, ScriptStatusWrongType, nil
		}
		// FUN_0040F5B0 first stops the owner's loop of that kind (FUN_0040F740),
		// so makeloop replaces rather than stacks.
		h.Loops.Stop(kind, args[1].Text)
		return consumed, h.Loops.Register(ScriptLoop{Kind: kind, Owner: strings.ToLower(args[1].Text), Callback: args[2].Text, Remaining: args[3].Int}), nil
	case "stoploop":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return 0, status, err
		}
		if len(args) != 2 || args[0].Kind != 3 || args[1].Kind != 3 {
			return 0, ScriptStatusMalformed, nil
		}
		kind, ok := LoopKindByName(args[0].Text)
		if !ok {
			return 0, 0x0a, nil
		}
		h.Loops.Stop(kind, args[1].Text)
		return consumed, 0, nil
	case "stopwalk":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return 0, status, err
		}
		if len(args) != 1 || args[0].Kind != 3 {
			return 0, ScriptStatusMalformed, nil
		}
		h.stopJobs(args[0].Text)
		return consumed, 0, nil
	case "debugger":
		return debuggerCommand(call)
	case "keyaborts":
		return h.keyAbortsCommand(call)
	case "halttheme":
		_, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return 0, status, err
		}
		if h.Env.HaltTheme != nil {
			h.Env.HaltTheme()
		}
		return consumed, 0, nil
	case "soundvol":
		// FUN_0040E910: soundvol(name, level) sets one sound's volume, 0..255.
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return 0, status, err
		}
		if len(args) != 2 || args[0].Kind != 3 {
			return 0, ScriptStatusMalformed, nil
		}
		if args[1].Kind != 4 {
			return 0, ScriptStatusWrongType, nil
		}
		level := int(args[1].Int)
		if level < 0 {
			level = 0
		} else if level > 0xff {
			level = 0xff
		}
		if h.Env.SoundVolume != nil {
			h.Env.SoundVolume(args[0].Text, level)
		}
		return consumed, 0, nil
	case "themevol":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return 0, status, err
		}
		if len(args) != 2 || args[0].Kind != 3 {
			return 0, ScriptStatusMalformed, nil
		}
		if args[1].Kind != 4 {
			return 0, ScriptStatusWrongType, nil
		}
		level := int(args[1].Int)
		if level < 0 {
			level = 0
		} else if level > 0xff {
			level = 0xff
		}
		if h.Env.ThemeVolume != nil {
			h.Env.ThemeVolume(args[0].Text, level)
		}
		return consumed, 0, nil
	case "turntodeg":
		actor, args, consumed, status, err := h.actorArgs(call, 2)
		if err != nil || status != 0 {
			return 0, status, err
		}
		if args[1].Kind != 4 {
			return 0, ScriptStatusWrongType, nil
		}
		return consumed, h.turnToDegree(actor, int16(args[1].Int&0xff)), nil
	case "walktostar":
		actor, args, consumed, status, err := h.actorArgs(call, 2)
		if err != nil || status != 0 {
			return 0, status, err
		}
		if args[1].Kind != 3 {
			return 0, ScriptStatusWrongType, nil
		}
		if status := nativeName(args[1].Text); status != 0 {
			return 0, status, nil
		}
		status, err = h.walkToStar(actor, args[1].Text)
		if err != nil || status != 0 {
			return 0, status, err
		}
		return consumed, 0, nil
	}
	if consumed, status, handled, err := h.hostCommand(name, call); handled {
		return consumed, status, err
	}
	if consumed, status, handled, err := h.soundCommand(name, call); handled {
		return consumed, status, err
	}
	if consumed, status, handled, err := h.puppetCommand(name, call); handled {
		return consumed, status, err
	}
	if consumed, status, handled, err := h.propCommand(name, call); handled {
		return consumed, status, err
	}
	if consumed, status, handled, err := h.scriptAttachCommand(name, call); handled {
		return consumed, status, err
	}
	if consumed, status, handled, err := h.worldCommand(name, call); handled {
		return consumed, status, err
	}
	return 0, 0, h.gap(call)
}

// packPoint packs x and y into a point dword the way the native reads it: x is the
// high word and y the low word (pointx reads the high word, pointy the low).
func packPoint(position [3]int16) int32 {
	return int32(uint32(uint16(position[0]))<<16 | uint32(uint16(position[1])))
}

// unpackPoint is the inverse of packPoint for the two components a point has. It
// returns [x, y, 0]: index 0 is the high word (x) and index 1 the low word (y), the
// same convention as scripts.Point. The third slot is not part of a packed point.
func unpackPoint(value int32) [3]int16 {
	return [3]int16{int16(uint32(value) >> 16), int16(uint32(value))}
}

// pointComponent is the selector shared by actorxyz, cameraxyz and
// playerxyz: 1 x, 2 y, 3 z, 4 the packed x:y pair; anything else is 0x0E.
func pointComponent(position [3]int16, selector int32) (int32, bool) {
	switch selector {
	case 1:
		return int32(position[0]), true
	case 2:
		return int32(position[1]), true
	case 3:
		return int32(position[2]), true
	case 4:
		return packPoint(position), true
	}
	return 0, false
}

// Value implements ScriptHost.
func (h *GameHost) Value(call *ScriptCall) (Record, int, uint16, error) {
	record, consumed, status, err := h.value(call)
	if status != 0 && h.Env.Diagnose != nil {
		h.Env.Diagnose(fmt.Sprintf("value %s returned status %#x", opcodeName(call), status))
	}
	return record, consumed, status, err
}

func (h *GameHost) value(call *ScriptCall) (Record, int, uint16, error) {
	name := opcodeName(call)
	number := func(value int32, consumed int) (Record, int, uint16, error) {
		return Record{Kind: 4, Data: uint32(value)}, consumed, 0, nil
	}
	boolean := func(value bool, consumed int) (Record, int, uint16, error) {
		return Record{Kind: 2, Data: boolWord(value)}, consumed, 0, nil
	}
	text := func(value string, consumed int) (Record, int, uint16, error) {
		record, status, err := call.Interpreter.Record(ScriptValue{Kind: 3, Text: value})
		return record, consumed, status, err
	}
	switch name {
	case "pointinstage":
		// FUN_00412690: the argument must be numeric (0x0E) and gives no result otherwise.
		// The result is a type-2 boolean: false unless a stage is open (DAT_00459A00) and
		// DAT_00459A02 is set, and otherwise the hit test on the stage view rectangle.
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 1 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		result, status := PointInStageValue(args[0].Kind, uint32(args[0].Int), h.stageIsOpen(), h.StageVisible != 0)
		if status != 0 {
			return Record{}, 0, status, nil
		}
		return result.Record(), consumed, 0, nil
	case "questiondialog":
		return h.questionDialog(call)
	case "textdialog":
		return h.textDialog(call)
	case "actorset", "actorstar", "actorpose", "actorowner", "actordeg", "actorvisible", "actorvalue", "actorscale", "actorspeed", "actordist":
		actor, _, consumed, status, err := h.actorArgs(call, 1)
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		switch name {
		case "actorset":
			return text(actor.Set, consumed)
		case "actorstar":
			return text(actor.Star, consumed)
		case "actorpose":
			return text(actor.Pose, consumed)
		case "actorowner":
			return text(actor.Owner, consumed)
		case "actordeg":
			return number(int32(actor.Heading), consumed)
		case "actorvisible":
			return boolean(actor.Visible, consumed)
		case "actorvalue":
			return number(actor.Value, consumed)
		case "actorscale":
			return number(actor.Scale, consumed)
		case "actorspeed":
			return number(int32(actor.Speed), consumed)
		case "actordist":
			// FUN_0040B070: a placed actor is projected now and is 32000 when
			// culled; otherwise the depth cached by the last projection.
			if !actor.Placed {
				return number(int32(actor.Depth), consumed)
			}
			distance, err := h.Env.Distance(actor)
			return Record{Kind: 4, Data: uint32(distance)}, consumed, 0, err
		}
	case "actorhitbox":
		// FUN_0040BD50: number 1 reads the z half-size and 2 the x and y one; "player" has its own box.
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 2 {
			return Record{}, 0, ScriptStatusMalformed, nil
		}
		if args[0].Kind != 3 || args[1].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		box := [2]int16{}
		if strings.EqualFold(args[0].Text, "player") {
			if h.Props != nil {
				box = h.Props.PlayerBox
			}
		} else {
			actor, status := h.Actors.Lookup(args[0].Text)
			if status != 0 {
				return Record{}, 0, status, nil
			}
			box = [2]int16{actor.HitboxWidth, actor.HitboxSide}
		}
		if args[1].Int != 1 && args[1].Int != 2 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		return number(int32(box[args[1].Int-1]), consumed)
	case "keyaborts":
		return h.keyAbortsValue(call)
	case "findfile":
		return h.findFileValue(call)
	case "countactors":
		_, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		return number(int32(h.Actors.Count()), consumed)
	case "indextoactor":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 1 || args[0].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		actor, ok := h.Actors.At(int(args[0].Int))
		if !ok {
			return Record{}, 0, 0x0a, nil
		}
		// FUN_0040D090 writes the owning cast's name into the slot after the index
		// check and before the actor name is returned.
		if status := h.actorCastResult(actor); status != 0 {
			return Record{}, 0, status, nil
		}
		return text(actor.Name, consumed)
	case "propdist":
		prop, _, consumed, status, err := h.propArgs(call, 1)
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		// FUN_0041F400: a path A prop (word 9 zero) answers its word 20, the walker word, with
		// no visibility test. A path B prop answers the depth FUN_00421820 stores when it keeps
		// the record, and 32000 when it does not. FUN_00421820 returns at once for a hidden record.
		if !prop.Projected {
			return number(int32(prop.Walker), consumed)
		}
		distance, err := h.Env.Distance(prop)
		return Record{Kind: 4, Data: uint32(distance)}, consumed, 0, err
	case "sqrt":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 1 || args[0].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		return number(int32(integerSquareRoot(uint32(args[0].Int))), consumed)
	case "countflats":
		count, open := h.openFlats()
		if !open {
			return Record{}, 0, StatusNoActiveStage, nil
		}
		_, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		return number(int32(count), consumed)
	case "indextoflat":
		count, open := h.openFlats()
		if !open {
			return Record{}, 0, StatusNoActiveStage, nil
		}
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 1 || args[0].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		index := int(args[0].Int)
		if index < 1 || index > count {
			return Record{}, 0, 0x0a, nil
		}
		name, ok := h.Env.FlatName(index - 1)
		if !ok {
			return Record{}, 0, 0x0a, nil
		}
		return text(name, consumed)
	case "flattoindex":
		if _, open := h.openFlats(); !open {
			return Record{}, 0, StatusNoActiveStage, nil
		}
		if h.Env.FlatIndex == nil {
			return Record{}, 0, 0, h.gap(call)
		}
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 1 || args[0].Kind != 3 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		flat, found := h.Env.FlatIndex(args[0].Text)
		if !found {
			return number(0, consumed)
		}
		return number(int32(flat+1), consumed)
	case "countbuttons":
		if _, open := h.openFlats(); !open {
			return Record{}, 0, StatusNoActiveStage, nil
		}
		if h.Env.FlatIndex == nil || h.Env.FlatButtonCount == nil {
			return Record{}, 0, 0, h.gap(call)
		}
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 1 || args[0].Kind != 3 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		flat, found := h.Env.FlatIndex(args[0].Text)
		if !found {
			return Record{}, 0, 0x0a, nil
		}
		count, err := h.Env.FlatButtonCount(flat)
		if err != nil {
			return Record{}, 0, 0, err
		}
		return number(int32(count), consumed)
	case "indextobutton":
		if _, open := h.openFlats(); !open {
			return Record{}, 0, StatusNoActiveStage, nil
		}
		if h.Env.FlatIndex == nil || h.Env.FlatButtonCount == nil || h.Env.FlatButtonName == nil {
			return Record{}, 0, 0, h.gap(call)
		}
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 2 || args[0].Kind != 3 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		flat, found := h.Env.FlatIndex(args[0].Text)
		if !found {
			return Record{}, 0, 0x0a, nil
		}
		if args[1].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		count, err := h.Env.FlatButtonCount(flat)
		if err != nil {
			return Record{}, 0, 0, err
		}
		index := int(args[1].Int)
		if index < 1 || index > count {
			return Record{}, 0, 0x0a, nil
		}
		name, err := h.Env.FlatButtonName(flat, index-1)
		if err != nil {
			return Record{}, 0, 0, err
		}
		return text(name, consumed)
	case "countglobals":
		_, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		var globals *VariableTable
		if call.Interpreter != nil {
			globals = call.Interpreter.Global
		}
		return number(int32(globals.Count()), consumed)
	case "indextoglobal":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 1 || args[0].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		var globals *VariableTable
		if call.Interpreter != nil {
			globals = call.Interpreter.Global
		}
		pascal, ok := globals.Name(int(args[0].Int) - 1)
		if !ok {
			return Record{}, 0, 0x0a, nil
		}
		return text(string(pascal[1:]), consumed)
	case "countscenes":
		count, open := h.openScenes()
		if !open {
			return Record{}, 0, StatusNoActiveSet, nil
		}
		_, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		return number(int32(count), consumed)
	case "indextoscene":
		count, open := h.openScenes()
		if !open {
			return Record{}, 0, StatusNoActiveSet, nil
		}
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 1 || args[0].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		index := int(args[0].Int)
		if index < 1 || index > count {
			return Record{}, 0, 0x0a, nil
		}
		name, ok := h.Env.SceneName(index - 1)
		if !ok {
			return Record{}, 0, 0x0a, nil
		}
		return text(name, consumed)
	case "countshops":
		_, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		return number(int32(len(h.Shops)), consumed)
	case "indextoshop":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 1 || args[0].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		index := int(args[0].Int)
		if index < 1 || index > len(h.Shops) {
			return Record{}, 0, 0x0a, nil
		}
		return text(h.Shops[index-1], consumed)
	case "countwalks":
		_, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		return number(int32(h.Actors.ActiveWalkCount()), consumed)
	case "indextowalk":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 1 || args[0].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		name, ok := h.Actors.ActiveWalkName(int(args[0].Int))
		if !ok {
			return Record{}, 0, 0x0a, nil
		}
		return text(name, consumed)
	case "countloops":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 1 || args[0].Kind != 3 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		kind, ok := LoopKindByName(args[0].Text)
		if !ok {
			return number(0, consumed)
		}
		return number(int32(h.Loops.LoopCount(kind)), consumed)
	case "indextoloop":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 2 || args[0].Kind != 3 || args[1].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		kind, ok := LoopKindByName(args[0].Text)
		if !ok {
			return Record{}, 0, 0x0a, nil
		}
		owner, found := h.Loops.LoopOwner(kind, int(args[1].Int))
		if !found {
			return Record{}, 0, 0x0a, nil
		}
		return text(owner, consumed)
	case "isloop":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 2 || args[0].Kind != 3 || args[1].Kind != 3 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		kind, ok := LoopKindByName(args[0].Text)
		return boolean(ok && h.Loops.LoopExists(kind, args[1].Text), consumed)
	case "countballs":
		_, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if h.Props == nil {
			return Record{}, 0, 0, fmt.Errorf("props are unavailable")
		}
		return number(int32(h.Props.ActiveBallCount()), consumed)
	case "indextoball":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 1 || args[0].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		if h.Props == nil {
			return Record{}, 0, 0, fmt.Errorf("props are unavailable")
		}
		name, ok := h.Props.ActiveBallName(int(args[0].Int))
		if !ok {
			return Record{}, 0, 0x0a, nil
		}
		return text(name, consumed)
	case "isball":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 1 || args[0].Kind != 3 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		if h.Props == nil {
			return Record{}, 0, 0, fmt.Errorf("props are unavailable")
		}
		return boolean(h.Props.BallActive(args[0].Text), consumed)
	case "countprops":
		_, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if h.Props == nil {
			return Record{}, 0, 0, fmt.Errorf("props are unavailable")
		}
		return number(int32(h.Props.TableCount()), consumed)
	case "indextoprop":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 1 || args[0].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		if h.Props == nil {
			return Record{}, 0, 0, fmt.Errorf("props are unavailable")
		}
		name, ok := h.Props.TableName(int(args[0].Int))
		if !ok {
			return Record{}, 0, 0x0a, nil
		}
		// FUN_00421210 writes the prop's owning shop name into the slot after the
		// index check and before the prop name is returned.
		if status := h.propShopResult(name); status != 0 {
			return Record{}, 0, status, nil
		}
		return text(name, consumed)
	case "countcasts":
		// FUN_0040D060 (opcode 20029) takes no arguments and returns DAT_004599E4
		// as a number. Like countprops, the empty parentheses are parsed through
		// call.Args(), and a nil hook is a gap.
		if h.Env.CastCount == nil {
			return Record{}, 0, 0, h.gap(call)
		}
		_, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		return number(int32(h.Env.CastCount()), consumed)
	case "indextocast":
		// FUN_0040D190 (opcode 20030) evaluates one argument. A non-number is
		// status 0x0E and an index outside 1..count is 0x0A. Otherwise the
		// 28-byte record at index-1 yields its 16-byte Pascal name field (record
		// +0x0C) as a string, through FUN_00421F60.
		if h.Env.CastCount == nil || h.Env.CastName == nil {
			return Record{}, 0, 0, h.gap(call)
		}
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 1 || args[0].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		index := int(args[0].Int)
		if index < 1 || index > h.Env.CastCount() {
			return Record{}, 0, 0x0a, nil
		}
		name, ok := h.Env.CastName(index - 1)
		if !ok {
			return Record{}, 0, 0x0a, nil
		}
		return text(name, consumed)
	case "actionframe":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 1 || args[0].Kind != 4 || args[0].Int != 1 && args[0].Int != 2 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		if h.Env.ActionFrame == nil {
			return Record{}, 0, 0, fmt.Errorf("%w: actionframe", ErrHostOpcodeUnimplemented)
		}
		latched, ok := h.Env.ActionFrame(int(args[0].Int))
		if !ok {
			return Record{}, 0, 0, fmt.Errorf("%w: actionframe(%d)", ErrHostOpcodeUnimplemented, args[0].Int)
		}
		return boolean(latched, consumed)
	case "iswalk":
		// FUN_004162B0 -> FUN_0040F840: true while any walk or turn slot
		// carries the name; the name is not resolved, so an unknown one is
		// simply false.
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 1 || args[0].Kind != 3 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		actor, missing := h.Actors.Lookup(args[0].Text)
		return boolean(missing == 0 && actor.Job != nil, consumed)
	case "actorxyz":
		actor, args, consumed, status, err := h.actorArgs(call, 2)
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if args[1].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		value, ok := pointComponent(actor.Position, args[1].Int)
		if !ok {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		return number(value, consumed)
	case "variable":
		// FUN_00416570: the value of the variable the string names.
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 1 || args[0].Kind != 3 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		table, id, status, err := call.Interpreter.variableByName(call.Locals, args[0].Text)
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		record, status, err := table.ReadValue(id, call.Interpreter.Strings)
		return record, consumed, status, err
	case "scenerow", "scenecol":
		// FUN_0041AFD0: the scene's cell row (its scene id) or column (its
		// direction id).
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 1 || args[0].Kind != 3 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		if h.currentSet() == "" {
			return Record{}, 0, 0x28, nil
		}
		if h.Env.SceneCell == nil {
			return Record{}, 0, 0, fmt.Errorf("%w: %s", ErrHostOpcodeUnimplemented, name)
		}
		x, y, found := h.Env.SceneCell(args[0].Text)
		if !found {
			return Record{}, 0, 0x0a, nil
		}
		if name == "scenecol" {
			return number(int32((x-128)/256), consumed)
		}
		return number(int32((y-128)/256), consumed)
	case "scenexyz":
		// FUN_004150C0: the named scene's cell as a world point, the cell
		// centre (256 a cell, plus 128), with z 0.
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 2 || args[0].Kind != 3 || args[1].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		if h.currentSet() == "" {
			return Record{}, 0, 0x28, nil
		}
		if h.Env.SceneCell == nil {
			return Record{}, 0, 0, fmt.Errorf("%w: scenexyz", ErrHostOpcodeUnimplemented)
		}
		x, y, found := h.Env.SceneCell(args[0].Text)
		if !found {
			return Record{}, 0, 0x0a, nil
		}
		value, ok := pointComponent([3]int16{x, y, 0}, args[1].Int)
		if !ok {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		return number(value, consumed)
	case "cameraxyz", "playerxyz":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if h.currentSet() == "" {
			return Record{}, 0, 0x28, nil
		}
		if len(args) != 1 || args[0].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		source := h.Env.Player
		if name == "cameraxyz" {
			source = h.Env.Camera
		}
		if source == nil {
			return Record{}, 0, 0, fmt.Errorf("%s has no position source", name)
		}
		value, ok := pointComponent(source(), args[0].Int)
		if !ok {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		return number(value, consumed)
	case "calcdeg", "calcdist":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 2 || args[0].Kind != 4 || args[1].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		from, to := unpackPoint(args[0].Int), unpackPoint(args[1].Int)
		if name == "calcdeg" {
			// FUN_004151E0 hands both unpacked points to FUN_004113F0.
			if h.Env.Heading == nil {
				return Record{}, 0, 0, fmt.Errorf("calcdeg has no bearing function")
			}
			return number(int32(h.Env.Heading(from, to)), consumed)
		}
		// FUN_00415290: integer square root of dx^2+dy^2, low 16 bits.
		dx, dy := int64(to[0])-int64(from[0]), int64(to[1])-int64(from[1])
		return number(int32(NativeIntegerSqrt(uint64(dx*dx+dy*dy))&0xffff), consumed)
	case "random":
		args, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if len(args) != 1 || args[0].Kind != 4 {
			return Record{}, 0, ScriptStatusWrongType, nil
		}
		if h.Random == nil {
			return Record{}, 0, 0, fmt.Errorf("random has no generator")
		}
		return number(int32(h.Random.Inclusive(uint32(args[0].Int))), consumed)
	case "currentset":
		_, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		return text(CurrentSetName(h.currentSet() != "", h.currentSet()), consumed)
	case "currentstage":
		_, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		// FUN_00412650: the open stage's header name (DAT_00459A14), or the fallback
		// "None" (the C string at DAT_0045D07D, which FUN_00427FC0 makes Pascal) with no stage.
		name := "None"
		if h.stageIsOpen() {
			name = ""
			if h.Env.StageName != nil {
				name = h.Env.StageName()
			}
		}
		return text(name, consumed)
	case "menuvisible":
		_, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		// FUN_00414F20 copies DAT_00459680 raw. FUN_00427FE0 sets it to 1 at startup,
		// and no other code writes it, so the value is always true.
		return Record{Kind: 2, Data: 1}, consumed, 0, nil
	case "pointinbutton":
		return h.pointInButton(call)
	case "result":
		return h.resultValue(call)
	case "frame", "framerate":
		_, consumed, status, err := call.Args()
		if err != nil || status != 0 {
			return Record{}, 0, status, err
		}
		if name == "framerate" {
			// FUN_00416540 returns DAT_004599CE, the value the framerate statement sets.
			return number(h.FrameInterval, consumed)
		}
		source := h.Env.Frame
		if source == nil {
			return Record{}, 0, 0, fmt.Errorf("%s has no source", name)
		}
		return number(source(), consumed)
	}
	if value, consumed, status, handled, err := h.hostValue(name, call); handled {
		return value, consumed, status, err
	}
	if value, consumed, status, handled, err := h.soundValue(name, call); handled {
		return value, consumed, status, err
	}
	if value, consumed, status, handled, err := h.puppetValue(name, call); handled {
		return value, consumed, status, err
	}
	if value, consumed, status, handled, err := h.propValue(name, call); handled {
		return value, consumed, status, err
	}
	if value, consumed, status, handled, err := h.worldValue(name, call); handled {
		return value, consumed, status, err
	}
	return Record{}, 0, 0, h.gap(call)
}

// Run compiles and runs a source statement as the System frame does, for
// engine-raised calls such as sendtocast("gang", initactors()).
func (h *GameHost) Run(in *Interpreter, source string) (uint16, error) {
	return in.RunSource(nil, source)
}
