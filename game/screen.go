package game

import (
	"encoding/binary"
	"image"
	"strings"

	"redust/render"
	"redust/scripts"
)

const (
	paletteBytes  = 0x800
	effectTicks   = 1000
	firstEffect   = 24001
	effectBarnIn  = 24001
	effectBarnOut = 24002
	effectIrisIn  = 24003
	effectIrisOut = 24004
	effectDown    = 24005
	effectUp      = 24006
	effectRight   = 24007
	effectLeft    = 24008
	effectSlats   = 24009
	effectWipeD   = 24010
	effectWipeU   = 24011
	effectWipeR   = 24012
	effectWipeL   = 24013
	effectPlain   = 24014
)

// livePalette lets mixclut read and set the palette on screen.
type livePalette struct{ r *Runtime }

func (p livePalette) Named(name string) ([]byte, bool, error) {
	palette, found := p.r.namedPalette(text(name))
	return palette, found, nil
}

func (p livePalette) Apply(clut, _ []byte) error {
	p.r.setPalette(clut)
	return p.r.present()
}

// namedPalette finds a palette by the name clut and the fades take.
func (r *Runtime) namedPalette(name scripts.ScriptValue) ([]byte, bool) {
	if name.Kind != kindText {
		return nil, false
	}
	switch lower := strings.ToLower(name.Text); {
	case lower == "current":
		return append([]byte(nil), r.palette...), true
	case lower == "set" && r.set != nil:
		return r.set.Palette(), true
	case lower == "stage" && r.stage != nil:
		return r.stage.PaletteRaw, true
	case lower == "puppet" && r.puppet != nil:
		return r.puppet.palette, true
	case lower == "black":
		return render.BlackPaletteRaw(), true
	}
	return nil, false
}

// setPalette loads a palette; its first entry always shows black and its last white.
func (r *Runtime) setPalette(palette []byte) {
	next := append([]byte(nil), palette[:paletteBytes]...)
	for channel := 2; channel < 8; channel++ {
		next[channel], next[paletteBytes-8+channel] = 0, 0xff
	}
	r.palette = next
}

func (r *Runtime) showPalette(name scripts.ScriptValue) (uint16, error) {
	palette, found := r.namedPalette(name)
	if !found {
		return statusUnknownFile, nil
	}
	r.setPalette(palette)
	return 0, r.present()
}

// blendPalette is the palette part way from one to another.
func blendPalette(from, to []byte, step, count int) []byte {
	step, count = max(step, 0), max(count, 1)
	if step >= count {
		return to
	}
	out := append([]byte(nil), from[:paletteBytes]...)
	for entry := 0; entry < paletteBytes; entry += 8 {
		for channel := entry + 2; channel < entry+8; channel += 2 {
			start, end := int(binary.LittleEndian.Uint16(from[channel:])), int(binary.LittleEndian.Uint16(to[channel:]))
			binary.LittleEndian.PutUint16(out[channel:], uint16(start+(end-start)*step/count))
		}
	}
	return out
}

func (r *Runtime) fadePalette(name scripts.ScriptValue, ticks int32, toBlack bool) (uint16, error) {
	palette, found := r.namedPalette(name)
	if !found {
		return statusUnknownFile, nil
	}
	from, to := render.BlackPaletteRaw(), palette
	if toBlack {
		from, to = to, from
	}
	count := max(int(ticks), 1)
	for step := 1; step <= count; step++ {
		until := r.ticks() + 1
		r.setPalette(blendPalette(from, to, step, count))
		if err := r.present(); err != nil {
			return 0, err
		}
		r.wait(func() bool { return int32(r.ticks()-until) >= 0 })
	}
	return 0, nil
}

func (r *Runtime) blackScreen() (uint16, error) {
	r.screen.Fill(r.screen.Bounds(), 0)
	return 0, r.present()
}

type strip struct {
	area image.Rectangle
	from image.Point
}

// effectStrips gives the pieces of the new picture each step of a transition shows.
func effectStrips(effect uint16) (steps, share int, at func(step int) []strip) {
	const w, h = PlayWidth, PlayHeight
	same := func(areas ...image.Rectangle) []strip {
		strips := make([]strip, len(areas))
		for index, area := range areas {
			strips[index] = strip{area, area.Min}
		}
		return strips
	}
	wide, tall := w/16+1, h/16+1
	switch effect {
	case effectBarnIn:
		return 8, 8, func(k int) []strip {
			return same(image.Rect(k*wide, 0, (k+1)*wide, h), image.Rect(w-(k+1)*wide, 0, w-k*wide, h))
		}
	case effectBarnOut:
		return 8, 8, func(k int) []strip {
			return same(image.Rect(w/2-(k+1)*wide, 0, w/2-k*wide, h), image.Rect(w/2+k*wide, 0, w/2+(k+1)*wide, h))
		}
	case effectIrisIn:
		across, down := w/12+1, h/12+1
		return 6, 6, func(k int) []strip {
			return same(image.Rect(0, k*down, w, (k+1)*down), image.Rect(0, h-(k+1)*down, w, h-k*down), image.Rect(k*across, 0, (k+1)*across, h), image.Rect(w-(k+1)*across, 0, w-k*across, h))
		}
	case effectIrisOut:
		across, down := w/2/16+1, h/2/16+1
		return 16, 16, func(k int) []strip {
			return same(image.Rect(w/2-(k+1)*across, h/2-(k+1)*down, w/2+(k+1)*across, h/2+(k+1)*down).Intersect(playArea))
		}
	case effectDown:
		return 15, 15, func(k int) []strip { return []strip{{image.Rect(0, 0, w, (k+1)*tall), image.Pt(0, h-(k+1)*tall)}} }
	case effectUp:
		return 15, 15, func(k int) []strip { return []strip{{image.Rect(0, h-(k+1)*tall, w, h), image.Point{}}} }
	case effectRight:
		return 15, 15, func(k int) []strip { return []strip{{image.Rect(0, 0, (k+1)*wide, h), image.Pt(w-(k+1)*wide, 0)}} }
	case effectLeft:
		return 15, 15, func(k int) []strip { return []strip{{image.Rect(w-(k+1)*wide, 0, w, h), image.Point{}}} }
	case effectSlats:
		every := h>>3 + 1
		return every, h, func(k int) (strips []strip) {
			for y := k; y < h; y += every {
				strips = append(strips, same(image.Rect(0, y, w, y+2).Intersect(playArea))...)
			}
			return strips
		}
	case effectWipeD:
		return 15, 15, func(k int) []strip { return same(image.Rect(0, k*tall, w, (k+1)*tall)) }
	case effectWipeU:
		return 15, 15, func(k int) []strip { return same(image.Rect(0, h-(k+1)*tall, w, h-k*tall)) }
	case effectWipeR:
		return 15, 15, func(k int) []strip { return same(image.Rect(k*wide, 0, (k+1)*wide, h)) }
	case effectWipeL:
		return 15, 15, func(k int) []strip { return same(image.Rect(w-(k+1)*wide, 0, w-k*wide, h)) }
	}
	return 0, 1, nil
}

// visualEffect redraws the whole picture out of sight and brings it on with a transition.
func (r *Runtime) visualEffect(call *scripts.ScriptCall) (int, uint16, error) {
	ticks, effect, used, status, err := call.EffectArguments()
	if err != nil || status != 0 {
		return 0, status, err
	}
	r.redraw(redrawAll)
	r.hidden++
	status, err = r.pump()
	r.hidden--
	if err != nil || status != 0 {
		return 0, status, err
	}
	steps, share, strips := effectStrips(effect)
	wait := uint32(max(int(max(min(ticks, effectTicks), 1))/share, 1))
	for step := range steps {
		until := r.ticks() + wait
		for _, piece := range strips(step) {
			area := piece.area.Intersect(playArea)
			from := piece.from.Add(area.Min.Sub(piece.area.Min))
			r.screen.Copy(r.canvas, image.Rectangle{Min: from, Max: from.Add(area.Size())}, area.Min.Add(image.Pt(PlayLeft, PlayTop)))
		}
		if err := r.present(); err != nil {
			return 0, 0, err
		}
		r.wait(func() bool { return int32(r.ticks()-until) >= 0 })
	}
	r.show(playArea)
	return used, 0, r.present()
}

func (r *Runtime) drawString(draw scripts.TextDraw) error {
	face, err := render.TextFace(draw.Bold, draw.Height)
	if err != nil {
		return err
	}
	drawText(r.screen, face, draw.Text, image.Pt(draw.X+PlayLeft, draw.Y+PlayTop), 0, r.screen.Bounds())
	return r.present()
}
