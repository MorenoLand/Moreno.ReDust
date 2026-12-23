package game

import (
	"encoding/binary"
	"fmt"
	"image"

	"redust/audio"
	"redust/render"
)

const (
	movieRows    = 0x8c2
	movieRowSize = 0x50
	movieDepth   = 5
)

const (
	movieWaitSound = 0x01
	movieAutoplay  = 0x04
	movieTimed     = 0x10
	movieKeyFrame  = 0x20
)

const (
	movieEnd = iota + 1
	movieGoto
	movieChain
	movieCall
	movieReturn
)

const (
	movieModeFixed   = 0x10
	movieModeFadeOut = 0x11
	movieModeFadeIn  = 0x12
)

const (
	movieContinue = iota
	movieDone
	movieAbort
)

type movieRow []byte

func (m movieRow) word(at int) int { return int(int16(binary.LittleEndian.Uint16(m[at:]))) }
func (m movieRow) long(at int) int { return int(int32(binary.LittleEndian.Uint32(m[at:]))) }

func (m movieRow) rect(at int) image.Rectangle {
	return image.Rectangle{Min: image.Pt(m.word(at+2), m.word(at)), Max: image.Pt(m.word(at+6), m.word(at+4))}
}

func (m movieRow) text(at int) string { return string(m[at+1 : at+1+int(m[at])]) }

type movieCaller struct {
	name  string
	frame int
}

// moviePlayer runs one playmovie: its blocks, and the movies they jump to.
type moviePlayer struct {
	r         *Runtime
	name      string
	next      string
	callers   []movieCaller
	block     uint32
	data      movieRow
	area      image.Rectangle
	picture   *render.Surface
	shared    bool
	shown     bool
	nextFrame int
	step      uint32
	theme     *audio.Player
	sound     *audio.Player
	sounds    map[uint32]audio.NativeSound
}

// playMovie plays a movie file and everything it chains to, in the movie's own palette.
func (r *Runtime) playMovie(name string) (uint16, error) {
	_, _ = r.setCursor("arrow")
	r.actionMask = 0
	r.tracks.HaltVoice()
	player := &moviePlayer{r: r, name: name}
	defer func() { r.movieName = "" }()
	defer player.stop()
	for start := 0; player.name != ""; {
		player.next, player.nextFrame, player.block, player.sounds = "", 0, 0, map[uint32]audio.NativeSound{}
		r.movieName = player.name
		file, status, err := r.find(player.name)
		if err != nil || status != 0 {
			return status, err
		}
		for first := true; first || player.block != 0; first = false {
			if err := player.playBlock(file, start); err != nil {
				return 0, fmt.Errorf("movie %s: %w", player.name, err)
			}
			start = 0
		}
		player.name, start = player.next, player.nextFrame
	}
	return 0, nil
}

func (p *moviePlayer) stop() {
	p.stopTheme()
	p.stopSound()
}

func (p *moviePlayer) stopTheme() {
	if p.theme != nil {
		_ = p.theme.Close()
		p.theme = nil
	}
}

func (p *moviePlayer) stopSound() {
	if p.sound != nil {
		_ = p.sound.Close()
		p.sound = nil
	}
}

func (p *moviePlayer) row(index int) movieRow {
	return p.data[movieRows+index*movieRowSize : movieRows+(index+1)*movieRowSize]
}

func (p *moviePlayer) frames() int { return p.data.word(0x18) }

func (p *moviePlayer) length(row movieRow) int { return max(p.data.long(0x26), row.long(2)) }

func (p *moviePlayer) playBlock(file string, index int) error {
	data, err := p.r.resource(file, p.block)
	if err != nil {
		return err
	}
	if len(data) < movieRows || len(data) < movieRows+movieRow(data).word(0x18)*movieRowSize || index >= movieRow(data).word(0x18) {
		return fmt.Errorf("the frame table is cut short")
	}
	p.data = data
	if p.block == 0 || p.data.word(0x1c) != 0 {
		p.stopTheme()
		if err := p.startTheme(file); err != nil {
			return err
		}
	}
	p.area = p.data.rect(0x1e)
	if p.shared = (p.area.Dx()+3)&^3 == PlayWidth && p.area.Dy() <= PlayHeight; p.shared {
		p.picture = p.r.canvas
	} else {
		p.picture = render.NewSurface((p.area.Dx()+3)&^3, p.area.Dy())
	}
	p.r.input.flush()
	p.shown = false
	result, err := p.run(file, &index)
	if err != nil {
		return err
	}
	p.stopSound()
	next := uint32(p.data.long(0x36))
	if p.next != "" || index != p.frames()-1 {
		next = 0
	}
	if result == movieAbort {
		p.next = ""
	}
	p.block = next
	p.r.input.flush()
	return nil
}

// run shows frames until the block ends.
func (p *moviePlayer) run(file string, index *int) (int, error) {
	due, timed := 0, 0
	for {
		p.r.wait(func() bool { return int32(p.r.ticks())-int32(due) >= 0 || due == 0 })
		now := int(p.r.ticks())
		row := p.row(*index)
		length := p.length(row)
		switch {
		case row.word(0x1a)&movieTimed == 0:
			timed, due = 0, now+length
		case timed == 0:
			due = now + length
			timed = due
		default:
			at, step, probe, ended := timed, length, *index, 0
			ahead := append(movieRow(nil), row...)
		search:
			for at < now {
				for {
					probe++
					at += step
					if probe >= p.frames() {
						ended = 1
						break search
					}
					area := ahead.rect(0x28)
					ahead = append(movieRow(nil), p.row(probe)...)
					area = area.Union(ahead.rect(0x28))
					for i, value := range []int{area.Min.Y, area.Min.X, area.Max.Y, area.Max.X} {
						binary.LittleEndian.PutUint16(ahead[0x28+i*2:], uint16(value))
					}
					step = p.length(ahead)
					if ahead.word(0x1a)&movieTimed == 0 {
						ended = 2
						break search
					}
					if ahead.word(0x1a)&movieKeyFrame != 0 {
						break
					}
				}
			}
			switch {
			case ended == 1 && at <= now:
				*index = p.frames() - 1
				return movieDone, nil
			case ended == 0 && at-now < now-timed && probe != *index, ended == 2 && at <= now:
				*index, row = probe, ahead
				due = at + step
			default:
				due = timed + length
			}
			timed = due
		}
		if err := p.playSound(file, row.long(0x20)); err != nil {
			return 0, err
		}
		if err := p.draw(file, row); err != nil {
			return 0, fmt.Errorf("frame %d: %w", *index, err)
		}
		frame := *index
		p.r.movieFrame = frame
		result, err := p.answer(file, row, index)
		if err != nil {
			return 0, err
		}
		if result == movieAbort {
			return result, nil
		}
		if result == movieContinue {
			for marker := range 2 {
				if p.data.word(0x2e+marker*2) == frame {
					p.r.actionMask |= 1 << marker
				}
			}
		}
		if row.word(0x1a)&movieWaitSound != 0 {
			p.waitSound()
		}
		if result == movieDone {
			return result, nil
		}
	}
}

func (p *moviePlayer) waitSound() {
	p.r.wait(func() bool { return p.sound == nil || !p.sound.IsPlaying() })
}

// playSound starts a frame's sound: a positive number is one of the block's own sounds, a
// negative one a resource that keeps playing when it is named again.
func (p *moviePlayer) playSound(file string, number int) error {
	if number == 0 || p.r.options.Audio == nil {
		return nil
	}
	resource := p.block + uint32(max(number, -number))
	sound, found := p.sounds[resource]
	if !found {
		data, err := p.r.resource(file, resource)
		if err != nil {
			return err
		}
		if sound, err = audio.DecodeNativeSoundResource(data); err != nil {
			return fmt.Errorf("sound %d: %w", number, err)
		}
		p.sounds[resource] = sound
	}
	p.stopSound()
	player, err := audio.NewNativePlaylist(p.r.options.Audio, []audio.NativeSound{sound}, []int{0}, -1)
	if err != nil {
		return err
	}
	p.sound = player
	player.Play()
	return nil
}

// startTheme queues the block's music, which replaces the game's theme.
func (p *moviePlayer) startTheme(file string) error {
	tracks, count := p.data.word(0x1c), p.data.word(0x34)
	if tracks == 0 || count == 0 || p.r.options.Audio == nil {
		return nil
	}
	sounds, events := make([]audio.NativeSound, tracks), make([]int, count)
	for index := range sounds {
		data, err := p.r.resource(file, p.block+uint32(p.data.word(0x1a)+index+1))
		if err != nil {
			return err
		}
		if sounds[index], err = audio.DecodeNativeSoundResource(data); err != nil {
			return fmt.Errorf("music %d: %w", index, err)
		}
	}
	for index := range events {
		events[index] = p.data.word(0x83e+index*2) - 1
	}
	p.r.haltTheme()
	player, err := audio.NewNativePlaylist(p.r.options.Audio, sounds, events, p.data.long(0x8be))
	if err != nil {
		return err
	}
	p.theme = player
	player.Play()
	return nil
}

// tick waits for the next clock tick after the last one drawn on.
func (p *moviePlayer) tick() {
	p.r.wait(func() bool { return int32(p.r.ticks()-p.step) >= 0 })
	p.step = p.r.ticks() + 1
}

func (p *moviePlayer) usePalette() {
	if !p.shown {
		p.r.setPalette(p.data[0x3e:0x83e])
		p.shown = true
	}
}

func (p *moviePlayer) fade(from, to []byte, steps int) error {
	for step := range steps {
		p.r.setPalette(blendPalette(from, to, step, steps-1))
		if err := p.r.present(); err != nil {
			return err
		}
		p.tick()
	}
	return nil
}

func (p *moviePlayer) draw(file string, row movieRow) error {
	mode, steps, area := row.word(6), max(int(int16(p.length(row))), 1), row.rect(0x28)
	if !area.Empty() {
		data, err := p.r.resource(file, p.block+uint32(row.long(0x1c)))
		if err != nil {
			return err
		}
		pixels, err := render.DecodeMoviePixels(data, p.picture.Pixels)
		if len(pixels.Pixels) == 0 {
			return err
		} else if err != nil {
			p.r.logf("movie %s: %v", p.name, err)
		}
		copy(p.picture.Pixels, pixels.Pixels)
	}
	p.step = p.r.ticks() + 1
	black, own := render.BlackPaletteRaw(), p.data[0x3e:0x83e]
	if mode == movieModeFadeOut || mode == movieModeFadeIn {
		p.blit(area)
		if mode == movieModeFadeOut {
			return p.fade(own, black, steps)
		}
		return p.fade(black, own, steps)
	}
	p.usePalette()
	if area.Empty() {
		if err := p.r.present(); err != nil {
			return err
		}
		for range steps {
			p.tick()
		}
		return nil
	}
	if mode != movieModeFixed {
		strips, err := movieStrips(mode, area, steps)
		if err != nil {
			return err
		}
		for step := range steps {
			for _, strip := range strips(step) {
				p.blit(strip)
			}
			if err := p.r.present(); err != nil {
				return err
			}
			p.tick()
		}
	}
	p.blit(area)
	return p.r.present()
}

func (p *moviePlayer) blit(area image.Rectangle) {
	area = area.Intersect(p.area).Intersect(p.picture.Bounds())
	offset := image.Pt(p.data.word(0x2c), p.data.word(0x2a))
	p.r.screen.Copy(p.picture, area, area.Min.Add(offset).Add(image.Pt(PlayLeft, PlayTop)))
}

// movieStrips gives the areas each step of a frame's entrance adds.
func movieStrips(mode int, area image.Rectangle, steps int) (func(step int) []image.Rectangle, error) {
	half := steps*2 + 2
	middle := image.Pt((area.Min.X+area.Max.X)>>1, (area.Min.Y+area.Max.Y)>>1)
	wide, tall := area.Dx()/half+1, area.Dy()/half+1
	columns := func(from, to int) image.Rectangle { return image.Rect(from, area.Min.Y, to, area.Max.Y) }
	rows := func(from, to int) image.Rectangle { return image.Rect(area.Min.X, from, area.Max.X, to) }
	switch mode {
	case 0:
		return func(step int) []image.Rectangle {
			return []image.Rectangle{columns(area.Min.X+step*wide, area.Min.X+(step+1)*wide), columns(area.Max.X-(step+1)*wide, area.Max.X-step*wide)}
		}, nil
	case 1:
		return func(step int) []image.Rectangle {
			return []image.Rectangle{columns(middle.X-(step+1)*wide, middle.X-step*wide), columns(middle.X+step*wide, middle.X+(step+1)*wide)}
		}, nil
	case 2:
		return func(step int) []image.Rectangle {
			return []image.Rectangle{rows(area.Min.Y+step*tall, area.Min.Y+(step+1)*tall), rows(area.Max.Y-(step+1)*tall, area.Max.Y-step*tall), columns(area.Min.X+step*wide, area.Min.X+(step+1)*wide), columns(area.Max.X-(step+1)*wide, area.Max.X-step*wide)}
		}, nil
	case 3:
		return func(step int) []image.Rectangle {
			reach := image.Pt((step+1)*wide, (step+1)*tall)
			return []image.Rectangle{{Min: middle.Sub(reach), Max: middle.Add(reach)}}
		}, nil
	case 8, 9:
		band := area.Dy()/steps + 1
		return func(step int) []image.Rectangle {
			if mode == 9 {
				return []image.Rectangle{rows(area.Max.Y-(step+1)*band, area.Max.Y-step*band)}
			}
			return []image.Rectangle{rows(area.Min.Y+step*band, area.Min.Y+(step+1)*band)}
		}, nil
	case 10, 11:
		band := area.Dx()/steps + 1
		return func(step int) []image.Rectangle {
			if mode == 11 {
				return []image.Rectangle{columns(area.Max.X-(step+1)*band, area.Max.X-step*band)}
			}
			return []image.Rectangle{columns(area.Min.X+step*band, area.Min.X+(step+1)*band)}
		}, nil
	case 12:
		return func(step int) (strips []image.Rectangle) {
			for top := area.Min.Y; top < area.Max.Y; top += steps + 1 {
				strips = append(strips, rows(top, top+step+1))
			}
			return strips
		}, nil
	}
	return nil, fmt.Errorf("frame mode %d is not one the shipped movies use", mode)
}

// skipped takes a pending key and reports the one that ends a movie.
func (p *moviePlayer) skipped() bool {
	event, found := p.r.input.take(eventKey)
	return found && event.skips()
}

// answer decides what follows a frame: the next one, a click area's action or the end.
func (p *moviePlayer) answer(file string, row movieRow, index *int) (int, error) {
	flags, count := row.word(0x1a), row.word(0)
	for {
		p.r.poll()
		if p.skipped() {
			return movieAbort, nil
		}
		if flags&movieTimed != 0 {
			if *index+1 < p.frames() {
				*index++
				return movieContinue, nil
			}
			return movieDone, nil
		}
		if flags&movieAutoplay != 0 && !p.r.input.pending(eventMouseDown) {
			count = 0
		}
		if count < 1 {
			return p.follow(row.word(0x16), row.word(0x18), row.text2(0x30), index)
		}
		for {
			point, stopped := p.click()
			if stopped && p.data.word(0x32) != 0 {
				return movieAbort, nil
			}
			at := row.long(0x24)
			for range count {
				record := append(append(movieRow(nil), p.data[at:min(at+0x30, len(p.data))]...), make([]byte, 0x30)...)
				kind := max(record.word(0), -record.word(0))
				if kind < movieEnd || kind > movieReturn {
					return movieAbort, nil
				}
				if point.In(record.rect(2)) {
					if err := p.playSound(file, record.long(10)); err != nil {
						return 0, err
					}
					target, name := record.word(14), ""
					switch kind {
					case movieChain:
						name = record.text(14)
					case movieCall:
						name = record.text(16)
					case movieGoto:
						if target == *index {
							if flags&movieWaitSound != 0 {
								p.waitSound()
							}
							at += 16
							continue
						}
					}
					return p.follow(kind, target, name, index)
				}
				at += [...]int{0, 14, 16, 0x2e, 0x30, 14}[kind]
			}
			if flags&movieAutoplay != 0 {
				break
			}
		}
	}
}

func (m movieRow) text2(at int) string {
	if at+1+int(m[at]) > len(m) {
		return ""
	}
	return m.text(at)
}

func (p *moviePlayer) follow(kind, target int, name string, index *int) (int, error) {
	switch kind {
	case movieEnd:
		return movieDone, nil
	case movieGoto:
		target = max(min(target, p.frames()-1), 0)
		if target == *index {
			return movieAbort, nil
		}
		*index = target
		return movieContinue, nil
	case movieChain:
		p.next, p.nextFrame = name, 0
		return movieDone, nil
	case movieCall:
		if len(p.callers) >= movieDepth {
			return movieAbort, nil
		}
		p.callers = append(p.callers, movieCaller{p.name, target})
		p.next, p.nextFrame = name, 0
		return movieDone, nil
	case movieReturn:
		if len(p.callers) == 0 {
			return movieAbort, nil
		}
		caller := p.callers[len(p.callers)-1]
		p.callers = p.callers[:len(p.callers)-1]
		p.next, p.nextFrame = caller.name, caller.frame
		return movieDone, nil
	}
	return movieAbort, nil
}

// click waits for a mouse press, or reports the key that ends a movie.
func (p *moviePlayer) click() (image.Point, bool) {
	for {
		event, found := p.r.input.take(eventMouseDown | eventMouseUp | eventKey | eventKeyUp)
		if !found {
			p.r.idle()
			continue
		}
		if event.kind == eventMouseDown {
			return unpack(event.point).Sub(image.Pt(p.data.word(0x2c), p.data.word(0x2a))), false
		}
		if event.skips() {
			return image.Point{}, true
		}
	}
}
