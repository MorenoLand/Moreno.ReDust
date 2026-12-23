// Package game runs the shipped scripts: it owns the open files, the picture and the main loop.
package game

import (
	"errors"
	"fmt"
	"image"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	ebitenaudio "github.com/hajimehoshi/ebiten/v2/audio"

	"redust/assets"
	"redust/audio"
	"redust/render"
	"redust/scripts"
	"redust/scripts/native"
)

const (
	ScreenWidth  = 640
	ScreenHeight = 480
	PlayWidth    = 512
	PlayHeight   = 384
	PlayLeft     = 64
	PlayTop      = 48
)

const (
	idleTicks    = 20
	pollsPerIdle = 50
	bootFile     = "BOOTFILE"
)

var playArea = image.Rect(0, 0, PlayWidth, PlayHeight)

var errQuit = errors.New("quit")

// Options selects what the runtime is wired to.
type Options struct {
	Workspace assets.Workspace
	Audio     *ebitenaudio.Context
	Saves     string
	Log       func(format string, args ...any)
	Debug     bool
}

// Runtime is the running game.
type Runtime struct {
	options   Options
	workspace assets.Workspace
	host      *scripts.GameHost
	scripts   *scripts.Interpreter
	actors    *scripts.ScriptActors
	props     *scripts.ScriptProps
	loops     *scripts.LoopScheduler
	random    scripts.NativeRandom

	caches   map[string]*assets.ResourceCache
	programs map[scriptKey]*scripts.Program
	sprites  map[spriteKey]*render.Sprite
	views    map[spriteKey]assets.PropView

	tracks     *audio.Tracks
	theme      *audio.Player
	themeTrack *audio.OpenTrack
	themeName  string
	themeVoice string

	stage        *assets.Stage
	flat         int
	set          *assets.Set
	setViews     []assets.SetView
	setRect      image.Rectangle
	setVisible   bool
	casts        []assets.Cast
	shops        []openShop
	actorSources map[*scripts.ActorRecord]actorSource
	propSources  map[string]propSource

	camera     render.NativeCamera
	lastMove   int
	moveRow    uint32
	preload    int
	background uint32

	flatCanvas *render.Surface
	setCanvas  *render.Surface
	setMask    render.DepthMask
	canvas     *render.Surface
	screen     *render.Surface
	palette    []byte
	level      int
	hidden     int
	lastFrame  uint32
	passes     int32
	movieName  string
	movieFrame int
	sending    int
	reported   bool
	running    bool
	queued     []string
	drawn      map[any]drawnSprite

	puppet     *puppetSession
	puppetShow bool
	actionMask int

	input    input
	cursor   pointer
	polls    int
	boxes    int
	lastSave string

	step     func() error
	stepErr  error
	quitting atomic.Bool

	pictureLock sync.Mutex
	picture     render.IndexedFrame
	pictureSeq  uint64
	Failures    []string
}

// New builds a runtime with nothing open; Run starts the boot script.
func New(options Options) (*Runtime, error) {
	r := &Runtime{
		options: options, workspace: options.Workspace,
		actors: scripts.NewScriptActors(), props: scripts.NewScriptProps(), loops: &scripts.LoopScheduler{},
		random: scripts.NewNativeRandom(scripts.NativeRandomSeed(native.NativeTickMilliseconds())),
		caches: map[string]*assets.ResourceCache{}, programs: map[scriptKey]*scripts.Program{},
		sprites: map[spriteKey]*render.Sprite{}, views: map[spriteKey]assets.PropView{},
		actorSources: map[*scripts.ActorRecord]actorSource{}, propSources: map[string]propSource{},
		flatCanvas: render.NewSurface(PlayWidth, PlayHeight), canvas: render.NewSurface(PlayWidth, PlayHeight),
		screen: render.NewSurface(ScreenWidth, ScreenHeight), palette: render.BlackPaletteRaw(),
		drawn: map[any]drawnSprite{}, setVisible: true, lastMove: moveForward,
	}
	r.camera.Progress = -1
	r.cursor.state.name = "arrow"
	r.tracks = audio.NewTracks(options.Workspace, options.Audio)
	r.tracks.Resolve = func(name string) (string, bool) {
		file, status, err := r.find(name)
		return file, err == nil && status == 0
	}
	r.tracks.OnClose = func(track *audio.OpenTrack) {
		if track == r.themeTrack {
			r.haltTheme()
		}
	}
	r.wire()
	return r, r.present()
}

func (r *Runtime) logf(format string, args ...any) {
	if r.options.Log != nil {
		r.options.Log(format, args...)
	}
}

func (r *Runtime) fail(format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	r.Failures = append(r.Failures, message)
	r.logf("script-gap %s", message)
}

func (r *Runtime) ticks() uint32 { return scripts.NativeFrameUnits(native.NativeTickMilliseconds()) }

// Quit makes the running game stop at its next wait.
func (r *Runtime) Quit() { r.quitting.Store(true) }

// idle gives the clock, the input and the window one step.
func (r *Runtime) idle() {
	r.polls = 0
	if r.step == nil {
		time.Sleep(time.Millisecond)
	} else if err := r.step(); err != nil {
		r.stepErr = err
		panic(errQuit)
	}
	if r.quitting.Load() {
		panic(errQuit)
	}
}

// poll counts reads of the clock, mouse and sound, so a script loop that only reads them still
// lets time pass.
func (r *Runtime) poll() {
	if r.polls++; r.polls >= pollsPerIdle {
		r.idle()
	}
}

func (r *Runtime) wait(ready func() bool) {
	for !ready() {
		r.idle()
	}
}

func (r *Runtime) waitTicks(ticks int32) {
	until := r.ticks() + uint32(max(ticks, 0))
	r.wait(func() bool { return int32(r.ticks()-until) >= 0 })
}

// Run plays the game until it quits. begin runs before the boot script and may load a game instead.
func (r *Runtime) Run(begin func() (loaded bool, err error)) (err error) {
	defer r.close()
	defer func() {
		if caught := recover(); caught != nil {
			if caught != errQuit {
				panic(caught)
			}
			err = r.stepErr
		}
	}()
	loaded := false
	if begin != nil {
		if loaded, err = begin(); err != nil {
			return err
		}
	}
	if !loaded {
		r.running = true
		r.message("boot()")
		r.running = false
	}
	idleAt := r.ticks() + idleTicks
	for {
		before := r.ticks()
		r.message("idle()")
		if len(r.queued) > 0 {
			source := r.queued[0]
			r.queued = r.queued[1:]
			r.running = true
			if err := r.lines(source); err != nil {
				r.fail("%s: %v", source, err)
			}
			r.running = false
		}
		if event, found := r.input.take(eventMouseDown | eventKey | eventRepeat | eventMouseUp); found {
			idleAt = r.ticks() + idleTicks
			r.dispatch(event)
		} else if int32(r.ticks()-idleAt) >= 0 {
			if err := r.preloadStep(); err != nil {
				return err
			}
		}
		if r.ticks() == before {
			r.idle()
		}
	}
}

// dispatch sends one input event to the boot script.
func (r *Runtime) dispatch(event event) {
	switch event.kind {
	case eventMouseDown:
		r.message(fmt.Sprintf("mousedown(%d)", int32(event.point)))
	case eventKey, eventRepeat:
		if event.modified {
			r.message("menustate()")
			if entry := menuCommand(event.key); entry != "" {
				r.message(fmt.Sprintf("menuselect(%q)", entry))
			}
			return
		}
		name := "keydown"
		if event.kind == eventRepeat {
			name = "keyrepeat"
		}
		r.message(fmt.Sprintf("%s(%q)", name, event.key))
	}
}

// message runs a boot script message, reporting whatever goes wrong.
func (r *Runtime) message(message string) uint16 {
	return r.send("sendtoboot(" + message + ")")
}

// lines runs script text as the body of a code block of its own.
func (r *Runtime) lines(text string) error {
	program, err := scripts.CompileText([]byte(strings.ReplaceAll("code lines()\n"+text+"\nendcode\n", "\n", "\r")))
	if err != nil {
		return err
	}
	status, err := r.scripts.RunSource([]scripts.ScriptFrame{{Program: &program, Me: "System", Target: "System", Label: "Boot Message: ", Last: true}}, "lines()")
	if err == nil && status != 0 {
		err = fmt.Errorf("status %#x", status)
	}
	return err
}

func (r *Runtime) send(source string) uint16 {
	r.sending++
	status, err := r.scripts.RunSource(nil, source)
	if err != nil {
		r.report("%s: %v at %s", source, err, r.scripts.Site())
	} else if status != 0 && status != scripts.ScriptStatusInterrupted {
		r.report("%s: status %#x at %s", source, status, r.scripts.Site())
	}
	if r.sending--; r.sending == 0 {
		r.reported = false
	}
	return status
}

// report notes the first thing to go wrong in a message; everything it was sent from fails too.
func (r *Runtime) report(format string, args ...any) {
	if !r.reported {
		r.reported = true
		r.fail(format, args...)
	}
}

// pump runs one pass of the engine: walks, balls, script loops, then one picture.
func (r *Runtime) pump() (uint16, error) {
	for _, step := range []func() (uint16, error){r.stepJobs, r.host.StepBalls, func() (uint16, error) { return r.loops.Pass(r.fireLoop) }} {
		if status, err := step(); err != nil || status != 0 {
			return status, err
		}
	}
	return 0, r.drawPass()
}

func (r *Runtime) stepJobs() (uint16, error) {
	return r.host.StepJobs(func(actor, message string) (uint16, error) {
		return r.send(fmt.Sprintf("sendtoactor(%q,%s)", actor, message)), nil
	})
}

// fireLoop sends a loop's message. An owner that has left ends the pass without being a fault.
func (r *Runtime) fireLoop(loop scripts.ScriptLoop) (uint16, error) {
	kind := scripts.LoopKindName(loop.Kind)
	if kind == "actor" {
		if _, status := r.actors.Lookup(loop.Owner); status != 0 {
			r.reported = r.sending > 0
			return status, nil
		}
	}
	return r.send(fmt.Sprintf("sendto%s(%q,%s())", kind, loop.Owner, loop.Callback)), nil
}

// drawPass draws the open puppet, or the world after moving the camera.
func (r *Runtime) drawPass() error {
	if r.puppet != nil && r.puppetShow {
		return r.drawPuppetRest()
	}
	r.passes++
	if r.set == nil || r.camera.Progress < 0 {
		return r.render()
	}
	return r.moveStep()
}

func (r *Runtime) close() {
	r.haltTheme()
	r.tracks.Close()
	if r.puppet != nil {
		_ = r.puppet.puppet.Close()
	}
	for _, shop := range r.shops {
		_ = shop.archive.Close()
	}
	if r.stage != nil {
		_ = r.stage.Close()
	}
	if r.set != nil {
		_ = r.set.Close()
	}
	for _, cache := range r.caches {
		_ = cache.Close()
	}
}
