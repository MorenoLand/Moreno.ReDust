package game

import (
	"fmt"
	"image"
	"strings"

	"redust/assets"
	"redust/render"
	"redust/scripts"
)

const (
	statusNoSet       = scripts.StatusNoActiveSet
	statusUnknownFile = 0x2b
	statusNoPuppet    = 0x2d
	statusTooMany     = 0x2e
)

const (
	kindBoolean = 2
	kindText    = 3
	kindNumber  = 4
)

type command func(call *scripts.ScriptCall) (int, uint16, error)
type value func(call *scripts.ScriptCall) (scripts.Record, int, uint16, error)

// host answers the statements that touch the running game and leaves the table ones to GameHost.
type host struct {
	*scripts.GameHost
	commands map[string]command
	values   map[string]value
}

func (h *host) Command(call *scripts.ScriptCall) (int, uint16, error) {
	if run, found := h.commands[call.Name()]; found {
		return run(call)
	}
	return h.GameHost.Command(call)
}

func (h *host) Value(call *scripts.ScriptCall) (scripts.Record, int, uint16, error) {
	if run, found := h.values[call.Name()]; found {
		return run(call)
	}
	return h.GameHost.Value(call)
}

// arguments evaluates a call's arguments and checks their kinds, one letter each: b, s, n or *.
func arguments(call *scripts.ScriptCall, kinds string) ([]scripts.ScriptValue, int, uint16, error) {
	args, used, status, err := call.ArgsSeparated(scripts.ScriptStatusMissingComma)
	if err != nil || status != 0 {
		return nil, 0, status, err
	}
	if len(args) < len(kinds) {
		return nil, 0, scripts.ScriptStatusMissingComma, nil
	} else if len(args) > len(kinds) {
		return nil, 0, scripts.ScriptStatusMalformed, nil
	}
	for index, arg := range args {
		if want := map[byte]uint16{'b': kindBoolean, 's': kindText, 'n': kindNumber, '*': arg.Kind}[kinds[index]]; arg.Kind != want {
			return nil, 0, scripts.ScriptStatusWrongType, nil
		}
	}
	return args, used, 0, nil
}

func statement(kinds string, run func(args []scripts.ScriptValue) (uint16, error)) command {
	return func(call *scripts.ScriptCall) (int, uint16, error) {
		args, used, status, err := arguments(call, kinds)
		if err == nil && status == 0 {
			status, err = run(args)
		}
		return used, status, err
	}
}

func reader(kinds string, run func(args []scripts.ScriptValue) (scripts.ScriptValue, uint16, error)) value {
	return func(call *scripts.ScriptCall) (scripts.Record, int, uint16, error) {
		args, used, status, err := arguments(call, kinds)
		if err != nil || status != 0 {
			return scripts.Record{}, 0, status, err
		}
		result, status, err := run(args)
		if err != nil || status != 0 {
			return scripts.Record{}, 0, status, err
		}
		record, status, err := call.Interpreter.Record(result)
		return record, used, status, err
	}
}

func boolean(set bool) scripts.ScriptValue {
	out := scripts.ScriptValue{Kind: kindBoolean}
	if set {
		out.Int = 1
	}
	return out
}

func number(count int) scripts.ScriptValue {
	return scripts.ScriptValue{Kind: kindNumber, Int: int32(count)}
}
func text(name string) scripts.ScriptValue { return scripts.ScriptValue{Kind: kindText, Text: name} }

func constant(read func() scripts.ScriptValue) value {
	return reader("", func([]scripts.ScriptValue) (scripts.ScriptValue, uint16, error) { return read(), 0, nil })
}

func pack(point image.Point) uint32   { return uint32(uint16(point.X))<<16 | uint32(uint16(point.Y)) }
func unpack(point uint32) image.Point { return image.Pt(int(int16(point>>16)), int(int16(point))) }

// wire connects the statements to the running game.
func (r *Runtime) wire() {
	table := &scripts.GameHost{Actors: r.actors, Props: r.props, Loops: r.loops, Random: &r.random, StageVisible: 1, FrameInterval: 3, PuppetParams: [8]int16{0, 0x80, 0xfa, 0xfb, 0x378, 0xc, 0, 0}}
	table.Env = r.environment()
	h := &host{GameHost: table}
	r.host, r.scripts = table, scripts.NewInterpreter(h)
	r.scripts.IdleLoop = r.idle
	r.scripts.Failed = func(status uint16) { r.report("status %#x at %s", status, r.scripts.Site()) }
	r.scripts.EscapeInterrupt = func() bool { return table.KeyAborts != 0 && r.input.escapeHeld() }
	named := func(run func(name string) (uint16, error)) command {
		return statement("s", func(args []scripts.ScriptValue) (uint16, error) { return run(args[0].Text) })
	}
	bare := func(run func() (uint16, error)) command {
		return statement("", func([]scripts.ScriptValue) (uint16, error) { return run() })
	}
	h.commands = map[string]command{
		"openstagefile": named(r.openStage), "opensetfile": named(r.openSet), "opencastfile": named(r.openCast), "openshopfile": named(r.openShopFile),
		"closestagefile": bare(r.closeStage), "closesetfile": bare(r.closeSet), "closecastfile": named(r.closeCast), "closeshopfile": named(r.closeShop),
		"openpuppetfile": named(r.openPuppet), "closepuppetfile": bare(r.closePuppet), "puppetspeak": named(r.speak),
		"playmovie": named(r.playMovie), "playtheme": named(r.playTheme),
		"gotoflat":      statement("*", func(args []scripts.ScriptValue) (uint16, error) { return r.gotoFlat(args[0]) }),
		"cursor":        named(r.setCursor),
		"blackscreen":   bare(r.blackScreen),
		"clut":          statement("*", func(args []scripts.ScriptValue) (uint16, error) { return r.showPalette(args[0]) }),
		"screentoblack": statement("*n", func(args []scripts.ScriptValue) (uint16, error) { return r.fadePalette(args[0], args[1].Int, true) }),
		"blacktoscreen": statement("*n", func(args []scripts.ScriptValue) (uint16, error) { return r.fadePalette(args[0], args[1].Int, false) }),
		"visualeffect":  r.visualEffect,
		"stagevisible":  r.stageVisibleStatement,
		"setvisible":    r.setVisibleStatement,
		"currentscene":  statement("s", func(args []scripts.ScriptValue) (uint16, error) { return r.gotoScene(args[0].Text) }),
		"currentdir":    statement("s", func(args []scripts.ScriptValue) (uint16, error) { return r.face(args[0].Text) }),
		"camerahi":      statement("b", func(args []scripts.ScriptValue) (uint16, error) { return 0, r.closeUpStatement(args[0].Bool()) }),
		"puppetclear": r.withPuppet("", func([]scripts.ScriptValue) (uint16, error) {
			r.puppet.choices, r.puppet.picked = nil, -1
			return 0, nil
		}),
		"puppetbevel": r.withPuppet("sn", r.addChoice),
		"puppetscramble": r.withPuppet("", func([]scripts.ScriptValue) (uint16, error) {
			scripts.PuppetScrambleChoices(r.puppet.choices, &r.random)
			return 0, nil
		}),
		"puppetsubtitle": r.withPuppet("s", func(args []scripts.ScriptValue) (uint16, error) { return 0, r.showSubtitle(args[0].Text) }),
		"puppetvisible": statement("b", func(args []scripts.ScriptValue) (uint16, error) {
			r.puppetShow = args[0].Bool()
			r.redraw(redrawAll)
			return 0, nil
		}),
		"flushevents": bare(func() (uint16, error) { r.input.flush(); return 0, nil }),
		"savegame":    named(r.saveGame),
		"opengame":    named(r.openGame),
		"quit":        bare(func() (uint16, error) { r.Quit(); return 0, nil }),
		"plugin": func(call *scripts.ScriptCall) (int, uint16, error) {
			_, used, status, err := call.Args()
			return used, status, err
		},
	}
	h.values = map[string]value{
		"currentscene":  constant(func() scripts.ScriptValue { return text(r.sceneName()) }),
		"currentdir":    constant(func() scripts.ScriptValue { return text(r.direction()) }),
		"stagevisible":  constant(func() scripts.ScriptValue { return boolean(r.host.StageVisible != 0) }),
		"setvisible":    constant(func() scripts.ScriptValue { return boolean(r.setVisible) }),
		"currentpuppet": constant(func() scripts.ScriptValue { return text(r.puppetName()) }),
		"puppetvisible": constant(func() scripts.ScriptValue { return boolean(r.puppetShow) }),
		"countpuppets": r.puppetReader("", func([]scripts.ScriptValue) (scripts.ScriptValue, uint16) {
			return number(len(r.puppet.file.Scripts)), 0
		}),
		"countbevels": r.puppetReader("", func([]scripts.ScriptValue) (scripts.ScriptValue, uint16) { return number(len(r.puppet.choices)), 0 }),
		"indextopuppet": r.puppetReader("n", func(args []scripts.ScriptValue) (scripts.ScriptValue, uint16) {
			if args[0].Int < 1 || int(args[0].Int) > len(r.puppet.file.Scripts) {
				return scripts.ScriptValue{}, scripts.StatusNameNotFound
			}
			return text(r.puppet.file.Scripts[args[0].Int-1].Name), 0
		}),
		"puppetevent": reader("n", func(args []scripts.ScriptValue) (scripts.ScriptValue, uint16, error) {
			if r.puppet == nil {
				return scripts.ScriptValue{}, statusNoPuppet, nil
			}
			event, err := r.puppetEvent(args[0].Int)
			return number(int(event)), 0, err
		}),
		"mouse":  constant(func() scripts.ScriptValue { r.poll(); return number(int(int32(r.input.pointer()))) }),
		"button": constant(func() scripts.ScriptValue { r.poll(); return boolean(r.input.leftDown()) }),
		"stilldown": constant(func() scripts.ScriptValue {
			r.poll()
			return boolean(r.input.leftDown() && !r.input.pending(eventMouseUp))
		}),
		"tick": constant(func() scripts.ScriptValue { r.poll(); return number(int(int32(r.ticks()))) }),
		"hittest": reader("n", func(args []scripts.ScriptValue) (scripts.ScriptValue, uint16, error) {
			name, kind, err := r.hitTest(unpack(uint32(args[0].Int)))
			r.host.SetResult(kind)
			return text(name), 0, err
		}),
		"pointinactor": reader("sn", func(args []scripts.ScriptValue) (scripts.ScriptValue, uint16, error) {
			actor, status := r.actors.Lookup(args[0].Text)
			if status != 0 {
				return scripts.ScriptValue{}, status, nil
			}
			hit, err := r.inside(r.actorBody(actor), unpack(uint32(args[1].Int)))
			return boolean(hit), 0, err
		}),
		"pointinprop": reader("sn", func(args []scripts.ScriptValue) (scripts.ScriptValue, uint16, error) {
			prop, found := r.props.Lookup(args[0].Text)
			if !found || !r.props.Known(args[0].Text) {
				return scripts.ScriptValue{}, scripts.StatusNameNotFound, nil
			}
			hit, err := r.inside(r.propBody(prop), unpack(uint32(args[1].Int)))
			return boolean(hit), 0, err
		}),
		"pointinset": reader("n", func(args []scripts.ScriptValue) (scripts.ScriptValue, uint16, error) {
			return boolean(r.setShown() && unpack(uint32(args[0].Int)).In(r.setRect)), 0, nil
		}),
		"pluginfx": r.pluginValue,
	}
	for _, name := range []string{"currentsound", "currentvoice", "sounddone", "voicedone"} {
		h.values[name] = func(call *scripts.ScriptCall) (scripts.Record, int, uint16, error) {
			r.poll()
			return h.GameHost.Value(call)
		}
	}
	r.wireSends(h)
}

func (r *Runtime) environment() scripts.GameHostEnv {
	tracks := r.tracks
	play := func(voice bool) func(name string) error {
		return func(name string) error {
			start := tracks.PlaySound
			if voice {
				start = func(name string) (bool, error) { return tracks.Play(name, true) }
			}
			found, err := start(name)
			if err == nil && !found {
				r.logf("sound %q is not in an open track", name)
			}
			return err
		}
	}
	return scripts.GameHostEnv{
		CurrentSet:  r.currentSet,
		ResolveStar: r.star,
		SetRect: func() (scripts.Rect, bool) {
			return scripts.Rect{Top: int16(r.setRect.Min.Y), Left: int16(r.setRect.Min.X), Bottom: int16(r.setRect.Max.Y), Right: int16(r.setRect.Max.X)}, r.set != nil
		},
		Player: func() [3]int16 { cell := r.playerCell(); return [3]int16{cell[0]<<8 + 0x80, cell[1]<<8 + 0x80, 0} },
		Camera: func() [3]int16 { return r.camera.Position },
		PlayerCenter: func() (x, y, z int32) {
			cell := r.playerCell()
			return int32(cell[0])<<8 + 0x80, int32(cell[1])<<8 + 0x80, int32(r.camera.Height)
		},
		PlayerHeading: func() int16 { return r.camera.Heading },
		BallBlocked:   func(x, y int) bool { return r.set != nil && r.set.ViewBlocked(x, y) },
		EndBall: func(name, message string) (uint16, error) {
			return r.send(fmt.Sprintf("sendtoprop(%q,endball(%q))", name, message)), nil
		},
		Frame:       func() int32 { return r.passes },
		ShiftKey:    func() bool { return r.input.held("shift") },
		Heading:     render.NativeActorHeadingToPoint,
		Vector:      render.NativeDirectionVector,
		Palette:     livePalette{r},
		FileExists:  func(name string) bool { _, status, err := r.find(name); return err == nil && status == 0 },
		Program:     r.program,
		Distance:    r.distance,
		CacheCounts: r.workspace.ResourceCacheRegistry().RowCounts,
		PropShop:    func(name string) string { return r.propSources[strings.ToLower(name)].shop },
		PuppetScripts: func() (names []string, open bool) {
			if r.puppet == nil {
				return nil, false
			}
			for _, script := range r.puppet.file.Scripts {
				names = append(names, script.Name)
			}
			return names, true
		},
		PropInstance: r.propInstance,
		PropViewListed: func(prop, view string) (bool, bool) {
			source, known := r.propSources[strings.ToLower(prop)]
			return known && source.definition.HasView(view), known
		},
		Ticks: r.ticks,
		Shop: func(name string) (string, uint32, bool) {
			shop, index := r.shopNamed(name)
			return shop.file, shop.script, index >= 0
		},
		CastCount: func() int { return len(r.casts) },
		CastName: func(index int) (string, bool) {
			if index < 0 || index >= len(r.casts) {
				return "", false
			}
			return r.casts[index].ScriptName, true
		},
		WarmRecords: func(string, string) ([]assets.WarmRecord, error) { return nil, nil },
		Theme:       func() string { r.refreshTheme(); return r.themeVoice },
		ThemeName:   func() string { r.refreshTheme(); return r.themeName },
		ThemeVolume: func(name string, level int) {
			if r.theme != nil && strings.EqualFold(name, r.themeName) {
				r.theme.SetVolume(float64(level) / 255)
			}
		},
		SoundVolume: tracks.SetVolume,
		HaltTheme:   r.haltTheme,
		ActionFrame: func(n int) (bool, bool) { return r.actionMask&(1<<(n-1)) != 0, true },
		Instanced: func(source, name string) {
			from, status := r.actors.Lookup(source)
			to, other := r.actors.Lookup(name)
			if status == 0 && other == 0 {
				r.actorSources[to] = r.actorSources[from]
			}
		},
		Diagnose: func(message string) {
			if r.options.Debug {
				r.logf("%s", message)
			}
		},
		SceneAtCell: func(row, column int16) (string, bool) {
			view, found := r.cellAt(row, column)
			return pascal(view.Name), found
		},
		SceneBuild: func(name string) (bool, bool) { view, found := r.sceneView(name); return view.Flags != 0, found },
		SceneCell: func(name string) (int16, int16, bool) {
			view, found := r.sceneView(name)
			return int16(view.DirectionID)<<8 + 0x80, int16(view.SceneID)<<8 + 0x80, found
		},
		SceneFloor: func(name string) (int16, bool) {
			view, found := r.sceneView(name)
			return int16(view.ReferenceIndex), found
		},
		SceneCount: func() (int, bool) { return len(r.setViews), r.set != nil },
		SceneName: func(index int) (string, bool) {
			if index < 0 || index >= len(r.setViews) {
				return "", false
			}
			return pascal(r.setViews[index].Name), true
		},
		ResolvePath: r.resolvePath,
		SetSize: func() (int16, int16, bool) {
			if r.set == nil {
				return 0, 0, false
			}
			width, height := r.set.SetSize()
			return width, height, true
		},
		CursorVisible: func(visible bool) { r.cursor.set(func(c *cursorState) { c.hidden = !visible }) },
		DrawString:    r.drawString,
		CurrentFlat:   func() string { return r.flatName(r.flat) },
		StageOpen:     func() bool { return r.stage != nil },
		StageName:     r.stageName,
		FlatCount: func() (int, bool) {
			if r.stage == nil {
				return 0, false
			}
			return len(r.stage.Scenes), true
		},
		FlatName: func(index int) (string, bool) {
			return r.flatName(index), r.stage != nil && index >= 0 && index < len(r.stage.Scenes)
		},
		FlatIndex:       r.flatIndex,
		FlatButtonCount: func(flat int) (int, error) { buttons, err := r.buttons(flat); return len(buttons), err },
		FlatButtonName: func(flat, index int) (string, error) {
			buttons, err := r.buttons(flat)
			if err != nil || index < 0 || index >= len(buttons) {
				return "", err
			}
			return pascal(buttons[index].Name), nil
		},
		FlatButtons: func(flat string) ([]scripts.SceneButton, bool, error) {
			index, found := r.flatIndex(flat)
			if !found {
				return nil, false, nil
			}
			handlers, err := r.buttons(index)
			buttons := make([]scripts.SceneButton, len(handlers))
			for at, handler := range handlers {
				buttons[at] = scripts.SceneButton{Name: pascal(handler.Name), Rect: [4]int16{handler.Top, handler.Left, handler.Bottom, handler.Right}}
			}
			return buttons, true, err
		},
		Sound: play(false), Voice: play(true), Tracks: tracks,
		Idle: r.idle, Pump: r.pump,
		Log:         r.options.Log,
		Dialogs:     &dialogs{r: r},
		ControlDown: func() bool { return r.input.held("control") },
	}
}

func (r *Runtime) resolvePath(set, star, actorStar string, position [3]int16) (*assets.Path, bool) {
	if r.set == nil || !strings.EqualFold(set, r.set.Name()) {
		return nil, false
	}
	path, found, err := (*assets.Path)(nil), false, error(nil)
	if strings.EqualFold(actorStar, "resume") {
		path, found, err = r.set.FindPathTo(star, position)
	} else {
		path, found, err = r.set.FindPath(star, actorStar)
	}
	if err != nil {
		r.fail("path to %q: %v", star, err)
	}
	return path, err == nil && found
}

// setCursor shows one of the engine's pointers; an unknown name is status 0x2B.
func (r *Runtime) setCursor(name string) (uint16, error) {
	name = strings.ToLower(name)
	if _, found := cursorShapes[name]; !found {
		return statusUnknownFile, nil
	}
	r.cursor.set(func(c *cursorState) { c.name = name })
	return 0, nil
}

func (r *Runtime) hitTest(point image.Point) (string, string, error) {
	record, found, err := r.hit(point)
	if err != nil {
		return "", scripts.HitLabelNone, err
	}
	if found {
		if record.prop {
			return record.name, scripts.HitLabelProp, nil
		}
		return record.name, scripts.HitLabelActor, nil
	}
	if r.setShown() && point.In(r.setRect) {
		return r.sceneName(), scripts.HitLabelScene, nil
	}
	if r.stage == nil || r.host.StageVisible == 0 || !point.In(playArea) {
		return "", scripts.HitLabelNone, nil
	}
	buttons, err := r.buttons(r.flat)
	for index := len(buttons) - 1; index >= 0; index-- {
		if b := buttons[index]; point.In(image.Rect(int(b.Left), int(b.Top), int(b.Right), int(b.Bottom))) {
			return pascal(b.Name), scripts.HitLabelButton, err
		}
	}
	return r.flatName(r.flat), scripts.HitLabelFlat, err
}

func (r *Runtime) stageVisibleStatement(call *scripts.ScriptCall) (int, uint16, error) {
	args, used, status, err := arguments(call, "b")
	if err != nil || status != 0 {
		return 0, status, err
	}
	if r.stage == nil {
		return 0, scripts.StatusNoActiveStage, nil
	}
	return used, 0, r.setStageVisible(args[0].Bool())
}

func (r *Runtime) setVisibleStatement(call *scripts.ScriptCall) (int, uint16, error) {
	if r.set == nil {
		return 0, statusNoSet, nil
	}
	args, used, status, err := arguments(call, "b")
	if err != nil || status != 0 {
		return 0, status, err
	}
	r.setVisible = args[0].Bool()
	r.redraw(redrawAll)
	return used, 0, nil
}

func (r *Runtime) closeUpStatement(fine bool) error {
	if fine {
		return r.closeUp()
	}
	return nil
}

// leave sends closescene() and then moves the player.
func (r *Runtime) leave(move func() error) (uint16, error) {
	set := r.set
	if status := r.whileSame(r.sceneSource("closescene()")); status != 0 {
		return quiet(status), nil
	}
	if r.set != set {
		return 0, nil
	}
	return 0, move()
}

// gotoScene walks a step ("strait", "left"...) or stands the player in a named scene.
func (r *Runtime) gotoScene(name string) (uint16, error) {
	if r.set == nil {
		return statusNoSet, nil
	}
	if move, found := map[string]int{"left": moveLeft, "right": moveRight, "strait": moveForward, "backwards": moveBackward}[strings.ToLower(name)]; found {
		return r.leave(func() error { return r.startMove(move) })
	}
	view, found := r.sceneView(name)
	if !found {
		return scripts.StatusNameNotFound, nil
	}
	cell := [2]int16{int16(view.DirectionID), int16(view.SceneID)}
	if r.playerCell() == cell {
		return 0, nil
	}
	return r.stand(cell[0], cell[1], -1)
}

func (r *Runtime) stand(x, y, direction int16) (uint16, error) {
	set := r.set
	status, err := r.leave(func() error { return r.place(x, y, direction) })
	if err != nil || status != 0 || r.set != set {
		return status, err
	}
	return r.sceneMessage("openscene()"), nil
}

var directions = []struct {
	name    string
	code    int16
	heading int16
}{{"north", 1, 0xc0}, {"south", 2, 0x40}, {"east", 3, 0}, {"west", 4, 0x80}}

func (r *Runtime) face(name string) (uint16, error) {
	if r.set == nil {
		return statusNoSet, nil
	}
	for _, direction := range directions {
		if strings.EqualFold(direction.name, name) {
			if r.camera.Dir == direction.code && !r.moving() {
				return 0, nil
			}
			return r.stand(-1, -1, direction.code)
		}
	}
	return scripts.StatusNameNotFound, nil
}

// direction names the way the player faces, or what the camera is doing.
func (r *Runtime) direction() string {
	if r.set == nil {
		return "nowhere"
	}
	for _, direction := range directions {
		if direction.heading == r.camera.Heading&0xff {
			if r.moving() {
				return "moving"
			}
			return direction.name
		}
	}
	return "turning"
}

func (r *Runtime) playTheme(name string) (uint16, error) {
	if strings.EqualFold(name, "none") {
		return 0, nil
	}
	found := r.tracks.Find(name)
	if found == nil {
		return scripts.StatusNameNotFound, nil
	}
	if r.refreshTheme(); r.themeName != "None" {
		return 0, nil
	}
	theme, err := found.Bank.LoadTheme(found.Name)
	if err != nil {
		return 0, err
	}
	r.themeTrack, r.themeName, r.themeVoice = found, found.Name, theme.FirstVoiceName()
	if r.options.Audio != nil {
		r.theme, err = theme.Play(r.options.Audio)
	}
	return 0, err
}

func (r *Runtime) haltTheme() {
	if r.theme != nil {
		_ = r.theme.Close()
	}
	r.theme, r.themeTrack, r.themeName, r.themeVoice = nil, nil, "None", "None"
}

// refreshTheme notices a theme that has played to its end.
func (r *Runtime) refreshTheme() {
	if r.themeName == "" || r.theme != nil && !r.theme.IsPlaying() {
		r.haltTheme()
	}
}

func (r *Runtime) pluginValue(call *scripts.ScriptCall) (scripts.Record, int, uint16, error) {
	args, used, status, err := call.Args()
	if err != nil || status != 0 {
		return scripts.Record{}, 0, status, err
	}
	if len(args) != 4 || args[0].Kind != kindText || args[1].Kind != kindText || args[2].Kind != kindNumber || args[3].Kind != kindNumber {
		return scripts.Record{}, 0, scripts.ScriptStatusWrongType, nil
	}
	if !strings.EqualFold(args[0].Text, "checkmove") {
		return scripts.Record{}, 0, scripts.StatusNameNotFound, nil
	}
	record, status, err := call.Interpreter.Record(text(checkersMove(args[1].Text, int(args[2].Int), args[3].Int != 0)))
	return record, used, status, err
}
