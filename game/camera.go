package game

import (
	"image"

	"redust/render"
)

const (
	moveLeft = iota + 1
	moveRight
	moveForward
	moveBackward
)

const (
	preloadStart = iota
	preloadRows
	preloadCloseUp
	preloadedCloseUp
	preloadedPlain
)

// aim sets the camera's destination for a move and finds the background row that shows it.
func (r *Runtime) aim(move int) (uint32, bool, error) {
	c := &r.camera
	c.Dest, c.DestDir = c.Cell, c.Dir
	turn := map[int][5]int16{moveLeft: {0, 4, 3, 1, 2}, moveRight: {0, 3, 4, 2, 1}}
	ahead := [5]image.Point{{}, {Y: -1}, {Y: 1}, {X: 1}, {X: -1}}
	if c.Dir < 1 || c.Dir > 4 {
		return 0, false, nil
	}
	switch move {
	case moveLeft, moveRight:
		c.DestDir = turn[move][c.Dir]
	case moveForward:
		c.Dest[0], c.Dest[1] = c.Cell[0]+int16(ahead[c.Dir].X), c.Cell[1]+int16(ahead[c.Dir].Y)
	case moveBackward:
		c.Dest[0], c.Dest[1] = c.Cell[0]-int16(ahead[c.Dir].X), c.Cell[1]-int16(ahead[c.Dir].Y)
	}
	return r.set.BackgroundResourceForPoints([3]int16{c.Cell[0], c.Cell[1], c.Dir}, [3]int16{c.Dest[0], c.Dest[1], c.DestDir})
}

// aimView finds the row whose first picture is the current view.
func (r *Runtime) aimView(first int) (uint32, bool, error) {
	row, found, err := r.aim(first)
	if err == nil && !found {
		row, found, err = r.aim(moveRight)
	}
	return row, found, err
}

func (r *Runtime) startMove(move int) error {
	if r.camera.Progress >= 0 {
		return nil
	}
	row, found, err := r.aim(move)
	if err != nil {
		return err
	}
	if !found {
		r.camera.Dest, r.camera.DestDir = r.camera.Cell, r.camera.Dir
		return nil
	}
	r.lastMove, r.moveRow, r.camera.Progress = move, row, 1
	if r.preload == preloadedCloseUp {
		r.camera.Progress = 0
	}
	return nil
}

// place stands the player in a cell; a negative value keeps the old one.
func (r *Runtime) place(x, y, direction int16) error {
	c, old := &r.camera, r.camera
	if x >= 0 {
		c.Cell[0] = x
	}
	if y >= 0 {
		c.Cell[1] = y
	}
	if direction >= 0 {
		c.Dir = direction
	}
	row, found, err := r.aimView(moveForward)
	if err != nil || !found {
		*c = old
		return err
	}
	c.Dest, c.DestDir = c.Cell, c.Dir
	r.lastMove, r.moveRow, c.Progress = moveForward, row, 0
	r.hidden++
	err = r.moveStep()
	r.hidden--
	c.Progress = -1
	return err
}

// moveStep shows the next picture of a move and announces the scene it ends in.
func (r *Runtime) moveStep() error {
	if err := r.loadBackground(r.moveRow + uint32(r.camera.Progress)); err != nil {
		return err
	}
	r.camera.Step()
	r.redraw(redrawSet)
	if err := r.render(); err != nil {
		return err
	}
	r.preload = preloadStart
	if r.camera.Progress < 0 {
		r.sceneMessage("openscene()")
	}
	return nil
}

func (r *Runtime) loadBackground(resource uint32) error {
	data, err := r.set.Resource(resource)
	if err != nil {
		return err
	}
	// A close-up only holds the pixels that differ from the view it replaces.
	var shown []byte
	if r.setCanvas.Width&3 == 0 && len(r.setCanvas.Pixels) == r.setRect.Dx()*r.setRect.Dy() {
		shown = r.setCanvas.Pixels
	}
	picture, err := render.DecodeMoviePixels(data, shown)
	if err != nil {
		return err
	}
	r.background = resource
	r.setCanvas = packed(picture)
	if picture.Consumed < len(data) {
		r.setMask = render.DepthMask(append([]byte(nil), data[picture.Consumed:]...))
	}
	return nil
}

// packed removes the row padding of a decoded picture.
func packed(picture render.MoviePixels) *render.Surface {
	surface := render.NewSurface(picture.Width, picture.Height)
	for y := 0; y < picture.Height; y++ {
		copy(surface.Pixels[y*surface.Width:(y+1)*surface.Width], picture.Pixels[y*picture.Pitch:])
	}
	return surface
}

// closeUp replaces the view with its finer still picture where the set has them.
func (r *Runtime) closeUp() error {
	if r.set == nil || !r.setVisible || r.camera.Progress >= 0 || r.preload >= preloadedCloseUp || !r.set.CloseUp() {
		return nil
	}
	return r.showCloseUp()
}

func (r *Runtime) showCloseUp() error {
	row, found, err := r.aimView(moveForward)
	r.camera.Dest, r.camera.DestDir = r.camera.Cell, r.camera.Dir
	if err != nil || !found {
		return err
	}
	if err := r.loadBackground(row + 5); err != nil {
		return err
	}
	r.redraw(redrawSet)
	r.preload = preloadedCloseUp
	return nil
}

// preloadStep is the quiet-time work: after a pause the view gains its finer picture.
func (r *Runtime) preloadStep() error {
	if r.set == nil || !r.setVisible || r.camera.Progress >= 0 || r.preload >= preloadedCloseUp {
		return nil
	}
	switch {
	case r.preload < preloadCloseUp:
		r.preload++
	case r.set.CloseUp():
		return r.showCloseUp()
	default:
		r.preload = preloadedPlain
	}
	return nil
}

func (r *Runtime) resetCamera() {
	r.preload, r.lastMove, r.lastFrame, r.camera.Progress = preloadStart, moveForward, 0, -1
}

func (r *Runtime) moving() bool { return r.camera.Progress >= 0 }
