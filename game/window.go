package game

import (
	"fmt"
	"image"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"redust/render"
)

var namedKeys = map[ebiten.Key]string{
	ebiten.KeyEscape: keyEscape, ebiten.KeyEnter: keyEnter, ebiten.KeyNumpadEnter: keyEnter, ebiten.KeyBackspace: keyErase, ebiten.KeyDelete: keyDelete,
	ebiten.KeyPageUp: keyPageUp, ebiten.KeyPageDown: keyPageDown, ebiten.KeyArrowUp: keyUp, ebiten.KeyArrowDown: keyDown, ebiten.KeyArrowLeft: keyLeft, ebiten.KeyArrowRight: keyRight,
}

const (
	repeatDelay = 30
	repeatEvery = 2
)

// window shows the running game and gives it the player's input.
type window struct {
	r        *Runtime
	done     chan error
	err      error
	picture  *ebiten.Image
	seen     uint64
	pixels   []byte
	pointers map[string]*ebiten.Image
	keys     []ebiten.Key
	typed    []rune
}

// Play runs the game in a window until it ends.
func (r *Runtime) Play(begin func() (loaded bool, err error)) error {
	icon, err := render.AppIcon()
	if err != nil {
		return fmt.Errorf("load window icon: %w", err)
	}
	ebiten.SetWindowIcon([]image.Image{icon})
	ebiten.SetWindowTitle("ReDust")
	ebiten.SetWindowSize(ScreenWidth, ScreenHeight)
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	ebiten.SetScreenFilterEnabled(false)
	ebiten.SetCursorMode(ebiten.CursorModeHidden)
	w := &window{r: r, done: make(chan error, 1), picture: ebiten.NewImage(ScreenWidth, ScreenHeight), pixels: make([]byte, ScreenWidth*ScreenHeight*4), pointers: map[string]*ebiten.Image{}}
	go func() { w.done <- r.Run(begin) }()
	if err := ebiten.RunGame(w); err != nil {
		return fmt.Errorf("run window: %w", err)
	}
	if w.done != nil {
		r.Quit()
		return <-w.done
	}
	return w.err
}

func (w *window) Update() error {
	select {
	case w.err = <-w.done:
		w.done = nil
		return ebiten.Termination
	default:
	}
	w.readPointer()
	w.readKeys()
	return nil
}

func (w *window) readPointer() {
	in := &w.r.input
	x, y := ebiten.CursorPosition()
	in.move(image.Pt(x-PlayLeft, y-PlayTop))
	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		in.press(true)
	}
	if inpututil.IsMouseButtonJustReleased(ebiten.MouseButtonLeft) {
		in.press(false)
	}
}

func (w *window) readKeys() {
	in, control := &w.r.input, ebiten.IsKeyPressed(ebiten.KeyControl)
	in.hold("shift", ebiten.IsKeyPressed(ebiten.KeyShift))
	in.hold("control", control)
	in.hold(keyEscape, ebiten.IsKeyPressed(ebiten.KeyEscape))
	w.keys = inpututil.AppendPressedKeys(w.keys[:0])
	fresh := false
	for _, key := range w.keys {
		held := inpututil.KeyPressDuration(key)
		fresh = fresh || held == 1
		repeat := held > repeatDelay && held%repeatEvery == 0
		if held != 1 && !repeat {
			continue
		}
		name := namedKeys[key]
		if control && !repeat {
			if text := strings.TrimPrefix(strings.TrimPrefix(key.String(), "Digit"), "Numpad"); len(text) == 1 {
				name = strings.ToLower(text)
			}
		}
		if name != "" {
			in.typeKey(name, repeat, control)
		}
	}
	if w.typed = ebiten.AppendInputChars(w.typed[:0]); control {
		return
	}
	for _, char := range w.typed {
		if char >= ' ' && char < 0x7f {
			in.typeKey(string(char), !fresh, false)
		}
	}
}

func (w *window) Draw(screen *ebiten.Image) {
	if shown, err := w.r.copyPicture(w.pixels, w.seen); err == nil && shown != w.seen {
		w.seen = shown
		w.picture.WritePixels(w.pixels)
	}
	screen.DrawImage(w.picture, nil)
	cursor := w.r.cursor.get()
	shape, known := cursorShapes[cursor.name]
	x, y := ebiten.CursorPosition()
	if cursor.hidden || !known || !image.Pt(x, y).In(screen.Bounds()) {
		return
	}
	if w.pointers[cursor.name] == nil {
		w.pointers[cursor.name] = ebiten.NewImageFromImage(shape.picture())
	}
	options := &ebiten.DrawImageOptions{}
	options.GeoM.Translate(float64(x-shape.hotspot.X), float64(y-shape.hotspot.Y))
	screen.DrawImage(w.pointers[cursor.name], options)
}

func (w *window) Layout(int, int) (int, int) { return ScreenWidth, ScreenHeight }
