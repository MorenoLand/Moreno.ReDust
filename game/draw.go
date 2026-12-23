package game

import (
	"errors"
	"fmt"
	"image"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"

	"redust/assets"
	"redust/render"
	"redust/scripts"
)

const (
	redrawSet = 1
	redrawAll = 2
	focal     = render.NativeActorFocalLength
	nearDepth = 0x20
	farDepth  = 0x600
	maxDrawn  = 99
)

// drawRecord is one sprite of a picture: scaled into the set view when bucket is used, else drawn as is.
type drawRecord struct {
	owner    any
	name     string
	prop     bool
	sprite   *render.Sprite
	key      spriteKey
	anchor   image.Point
	size     image.Point
	depth    int16
	bucket   int
	rect     image.Rectangle
	unscaled bool
}

// drawnSprite is what a sprite looked like in the last picture.
type drawnSprite struct {
	key    spriteKey
	anchor image.Point
	size   image.Point
	rect   image.Rectangle
}

func (r *Runtime) redraw(level int) { r.level = max(r.level, level) }

// forget drops a closed sprite and repaints where it was.
func (r *Runtime) forget(owner any) { delete(r.drawn, owner) }

func (r *Runtime) setShown() bool { return r.set != nil && r.setVisible }

// body is what actors and props share when they are drawn.
type body struct {
	owner    any
	name     string
	prop     bool
	visible  bool
	placed   bool
	set      string
	heading  int16
	anchor   image.Point
	position [3]int16
	depth    *int16
	cursor   *int16
	scale    int32
	zClip    int16
	view     func() (string, assets.PropView, bool, error)
}

func (r *Runtime) actorBody(actor *scripts.ActorRecord) body {
	b := body{owner: actor, name: actor.Name, visible: actor.Visible, placed: actor.Placed, set: actor.Set, heading: actor.Heading, position: actor.Position, depth: &actor.Depth, cursor: &actor.Frame, scale: actor.Scale, zClip: actor.ZClip}
	b.anchor = image.Pt(int(actor.Position[0]), int(actor.Position[1]))
	if !actor.Placed {
		b.anchor = image.Pt(int(actor.AnchorX), int(actor.AnchorY))
	}
	b.view = func() (string, assets.PropView, bool, error) {
		source := r.actorSources[actor]
		resource, found := source.record.PoseResource(actor.Pose)
		if !found {
			return "", assets.PropView{}, false, nil
		}
		view, err := r.view(source.cast.Name, actor.Pose, resource)
		return source.cast.Name, view, err == nil, err
	}
	return b
}

func (r *Runtime) propBody(prop *scripts.PropRecord) body {
	b := body{owner: prop, name: prop.Name, prop: true, visible: prop.Visible, placed: prop.Projected, set: prop.Set, heading: prop.Degree, position: [3]int16{int16(prop.X), int16(prop.Y), int16(prop.Z)}, depth: &prop.Walker, cursor: &prop.Frame, scale: prop.Scale, zClip: int16(prop.ZClip)}
	b.anchor = image.Pt(int(prop.AnchorX), int(prop.AnchorY))
	b.view = func() (string, assets.PropView, bool, error) {
		source := r.propSources[strings.ToLower(prop.Name)]
		shop, index := r.shopNamed(source.shop)
		if index < 0 {
			return "", assets.PropView{}, false, nil
		}
		resource, found := source.definition.ViewResource(prop.View)
		if !found {
			return "", assets.PropView{}, false, nil
		}
		view, err := r.view(shop.file, prop.View, resource)
		return shop.file, view, err == nil, err
	}
	return b
}

// record works out how a body looks now. Only a real picture advances its frames.
func (r *Runtime) record(b body, advance bool) (drawRecord, bool, error) {
	out := drawRecord{owner: b.owner, name: b.name, prop: b.prop}
	if !b.visible {
		return out, false, nil
	}
	angle, depth, far, screen := b.heading, 0, 0, image.Point{}
	if b.placed {
		if !r.setShown() || !strings.EqualFold(b.set, r.set.Name()) {
			return out, false, nil
		}
		c := r.camera
		centre := image.Pt((r.setRect.Min.X+r.setRect.Max.X)/2, (r.setRect.Min.Y+r.setRect.Max.Y)/2)
		projected := render.NativeProjectQ14(int(b.position[0]), int(b.position[1]), int(b.position[2]), int(c.Position[0]), int(c.Position[1]), int(c.Position[2]), c.Heading, focal, centre.X, centre.Y)
		depth, screen = projected.Depth, image.Pt(int(int16(projected.Screen.X)), int(int16(projected.Screen.Y)))
		far = max(int(int16(depth)-b.zClip-c.Pullback+0x80), 0)
		if depth < nearDepth || far > farDepth {
			return out, false, nil
		}
		angle = (b.heading - render.NativeActorHeadingToPoint(b.position, c.Position)) & 0xff
	}
	file, view, found, err := b.view()
	if err != nil || !found {
		return out, false, err
	}
	frame, err := view.FrameInfo(int(*b.cursor), angle)
	if advance {
		*b.cursor = assets.NextFrameCursor(*b.cursor, view.FrameCount())
	}
	if errors.Is(err, assets.ErrPropFrameNoVariant) {
		return out, false, nil
	} else if err != nil {
		return out, false, err
	}
	height, width := int(frame.Bottom)-int(frame.Top), int(frame.Right)-int(frame.Left)
	corner, clip := image.Point{}, playArea
	if b.placed {
		metric := int(int16(b.scale * int32(frame.Metric) / 1000))
		size := image.Pt(int(int16(metric*width/depth)), int(int16(metric*height/depth)))
		if width != 0 && height != 0 {
			corner = image.Pt(screen.X-int(frame.OriginX)*size.X/width, screen.Y-int(frame.OriginY)*size.Y/height)
		}
		out.anchor, out.size, out.depth, out.bucket = screen, size, int16(depth), far>>6
		clip = r.setRect
		out.rect = image.Rectangle{Min: corner, Max: corner.Add(size)}.Intersect(clip)
	} else {
		corner = b.anchor.Sub(image.Pt(int(frame.OriginX), int(frame.OriginY)))
		out.anchor, out.size, out.depth = b.anchor, image.Pt(width, height), *b.depth
		out.rect = image.Rectangle{Min: corner, Max: corner.Add(out.size)}.Intersect(clip)
	}
	if out.rect.Empty() {
		return out, false, nil
	}
	if b.placed && advance {
		*b.depth = int16(depth)
	}
	out.unscaled, out.key = out.depth < 0, spriteKey{file, frame.Resource}
	out.sprite, err = r.sprite(file, frame.Resource)
	return out, err == nil, err
}

// eachBody visits every actor and then every prop in table order.
func (r *Runtime) eachBody(visit func(body) error) error {
	for index := 1; index <= r.actors.Count(); index++ {
		actor, _ := r.actors.At(index)
		if err := visit(r.actorBody(actor)); err != nil {
			return err
		}
	}
	for _, name := range r.props.TableNames() {
		if err := visit(r.propBody(r.props.Get(name))); err != nil {
			return err
		}
	}
	return nil
}

func sortRecords(records []drawRecord) {
	for i := range records {
		for k := i + 1; k < len(records); k++ {
			if records[k].depth > records[i].depth {
				records[i], records[k] = records[k], records[i]
			}
		}
	}
}

// damage is the list of areas that differ from the shown picture.
type damage []image.Rectangle

func (d *damage) add(area image.Rectangle) {
	if area.Empty() {
		return
	}
	for index := range *d {
		if (*d)[index].Overlaps(area) {
			(*d)[index] = (*d)[index].Union(area)
			return
		}
	}
	*d = append(*d, area)
}

func (d *damage) merge() {
	for i := 0; i < len(*d); i++ {
		for k := i + 1; k < len(*d); {
			if (*d)[i].Overlaps((*d)[k]) {
				(*d)[i] = (*d)[i].Union((*d)[k])
				*d = append((*d)[:k], (*d)[k+1:]...)
				continue
			}
			k++
		}
	}
}

// render draws the world and shows the changed areas once the frame time has passed.
func (r *Runtime) render() error {
	var changed damage
	switch r.level {
	case redrawSet:
		changed.add(r.setRect)
	case redrawAll:
		changed.add(playArea)
	}
	r.level = 0
	var records []drawRecord
	err := r.eachBody(func(b body) error {
		record, shown, err := r.record(b, true)
		if err != nil {
			return fmt.Errorf("draw %s: %w", b.name, err)
		}
		last, had := r.drawn[b.owner]
		if !shown {
			if had {
				changed.add(last.rect)
				delete(r.drawn, b.owner)
			}
			return nil
		}
		if len(records) < maxDrawn {
			records = append(records, record)
		}
		now := drawnSprite{key: record.key, anchor: record.anchor, size: record.size, rect: record.rect}
		if !had || last.key != now.key || last.anchor != now.anchor || last.size != now.size {
			if had {
				changed.add(last.rect)
			}
			changed.add(now.rect)
			r.drawn[b.owner] = now
		}
		return nil
	})
	if err != nil {
		return err
	}
	sortRecords(records)
	changed.merge()
	if len(changed) > 0 {
		r.compose(records)
	}
	until := r.lastFrame + uint32(max(r.host.FrameInterval, 0))
	r.wait(func() bool { return int32(r.ticks()-until) >= 0 })
	r.lastFrame = r.ticks()
	if r.hidden > 0 || len(changed) == 0 {
		return nil
	}
	for _, area := range changed {
		r.show(area)
	}
	return r.present()
}

// compose draws the flat, the set view and the sprites on the play canvas.
func (r *Runtime) compose(records []drawRecord) {
	r.canvas.Copy(r.flatCanvas, playArea, image.Point{})
	view := r.setCanvas
	if r.setShown() {
		view = render.NewSurface(r.setCanvas.Width, r.setCanvas.Height)
		copy(view.Pixels, r.setCanvas.Pixels)
	}
	for start := 0; start < len(records); {
		// Scaled sprites draw through a view the size of the set, unscaled ones on the whole area.
		end := start
		for end < len(records) && records[end].unscaled == records[start].unscaled {
			end++
		}
		if records[start].unscaled {
			if start == 0 {
				r.copyView(view)
			}
			for _, record := range records[start:end] {
				r.canvas.Draw(record.sprite, record.anchor, playArea)
			}
		} else if r.setShown() {
			for _, record := range records[start:end] {
				view.DrawScaled(record.sprite, record.anchor.Sub(r.setRect.Min), record.size, r.setMask, record.bucket)
			}
			r.copyView(view)
		}
		start = end
	}
	if len(records) == 0 {
		r.copyView(view)
	}
}

func (r *Runtime) copyView(view *render.Surface) {
	if r.setShown() {
		r.canvas.Copy(view, view.Bounds(), r.setRect.Min)
	}
}

func (r *Runtime) show(area image.Rectangle) {
	r.screen.Copy(r.canvas, area, area.Min.Add(image.Pt(PlayLeft, PlayTop)))
}

// present hands the screen to the window in the live palette.
func (r *Runtime) present() error {
	palette, err := render.PaletteStateFromRaw(r.palette)
	if err != nil {
		return err
	}
	r.publish(render.IndexedFrame{Width: ScreenWidth, Height: ScreenHeight, Pixels: r.screen.Pixels, Palette: palette.Colors()})
	return nil
}

func (r *Runtime) publish(frame render.IndexedFrame) {
	r.pictureLock.Lock()
	frame.Pixels = append(r.picture.Pixels[:0], frame.Pixels...)
	r.picture = frame
	r.pictureSeq++
	r.pictureLock.Unlock()
}

// copyPicture turns the shown picture into RGBA when it changed since the given sequence number.
func (r *Runtime) copyPicture(target []byte, since uint64) (uint64, error) {
	r.pictureLock.Lock()
	defer r.pictureLock.Unlock()
	if r.pictureSeq == since {
		return since, nil
	}
	colors, err := r.picture.Colors()
	copy(target, colors)
	return r.pictureSeq, err
}

// hit finds the nearest sprite under a point.
func (r *Runtime) hit(point image.Point) (drawRecord, bool, error) {
	var records []drawRecord
	err := r.eachBody(func(b body) error {
		record, shown, err := r.record(b, false)
		if shown && len(records) < maxDrawn {
			records = append(records, record)
		}
		return err
	})
	if err != nil {
		return drawRecord{}, false, err
	}
	sortRecords(records)
	for index := len(records) - 1; index >= 0; index-- {
		record := records[index]
		if !point.In(record.rect) {
			continue
		}
		if record.unscaled {
			if record.sprite.Hit(record.anchor, point) {
				return record, true, nil
			}
			continue
		}
		if !record.sprite.HitScaled(record.anchor, record.size, point) {
			continue
		}
		// The engine keeps the point relative to the set for the sprites that follow.
		point = point.Sub(r.setRect.Min)
		if r.setMask.Visible(point, r.setRect.Size(), record.bucket) {
			return record, true, nil
		}
	}
	return drawRecord{}, false, nil
}

// distance is how far a placed sprite is from the camera, or 32000 when none of it is shown.
func (r *Runtime) distance(owner any) (int32, error) {
	var b body
	switch owner := owner.(type) {
	case *scripts.ActorRecord:
		b = r.actorBody(owner)
	case *scripts.PropRecord:
		b = r.propBody(owner)
	}
	if record, shown, err := r.record(b, false); err != nil || shown {
		return int32(record.depth), err
	}
	return 32000, nil
}

// inside tests a point against one sprite, ignoring what covers it.
func (r *Runtime) inside(b body, point image.Point) (bool, error) {
	record, shown, err := r.record(b, false)
	if err != nil || !shown || !point.In(record.rect) {
		return false, err
	}
	if record.unscaled {
		return record.sprite.Hit(record.anchor, point), nil
	}
	return record.sprite.HitScaled(record.anchor, record.size, point), nil
}

// drawText writes text with its baseline at the point in one palette colour.
func drawText(surface *render.Surface, face font.Face, text string, baseline image.Point, ink byte, clip image.Rectangle) {
	coverage := image.NewAlpha(surface.Bounds())
	drawer := font.Drawer{Dst: coverage, Src: image.Opaque, Face: face, Dot: fixed.P(baseline.X, baseline.Y)}
	drawer.DrawString(text)
	clip = clip.Intersect(surface.Bounds())
	for y := clip.Min.Y; y < clip.Max.Y; y++ {
		for x := clip.Min.X; x < clip.Max.X; x++ {
			if coverage.Pix[y*coverage.Stride+x] >= 128 {
				surface.Pixels[y*surface.Width+x] = ink
			}
		}
	}
}
