package game

import (
	"encoding/binary"
	"fmt"
	"image"

	"redust/assets"
	"redust/audio"
	"redust/render"
	"redust/scripts"
)

const (
	puppetPalette      = 0x3a
	puppetIdleTimes    = 0x83a
	puppetIdleReach    = 0x84a
	puppetName         = 0x85e
	puppetVoiced       = 0x20
	puppetBevels       = 1
	bevelCount         = 0x16
	bevelRows          = 0x18
	bevelRowSize       = 0x128
	choiceLimit        = 5
	choiceTop          = 264
	choiceHeight       = 24
	subtitleTop        = 224
	rememberedLines    = 3
	eventSkipped       = -1
	eventTimedOut      = -2
	unheardLinePause   = 60
	paramPaletteFrom   = 0
	paramPaletteTo     = 1
	paramTextInk       = 2
	paramHighlight     = 3
	paramSubtitles     = 6
	paramNoIdle        = 7
	puppetBackdropSlot = 0
)

var (
	puppetView  = image.Rect(0, 0, PlayWidth, choiceTop)
	choiceView  = image.Rect(0, choiceTop, PlayWidth, PlayHeight)
	panelAnchor = image.Pt(256, 324)
)

type choicePanel struct {
	choices []scripts.PuppetChoice
	picked  int
}

// puppetSession is an open conversation.
type puppetSession struct {
	name     string
	title    string
	file     assets.PuppetFile
	puppet   *render.Puppet
	speech   assets.PuppetSpeechTable
	header   []byte
	bevels   []byte
	palette  []byte
	choices  []scripts.PuppetChoice
	picked   int
	previous choicePanel
	lines    []int
	skipped  bool
}

func (r *Runtime) puppetName() string {
	if r.puppet == nil {
		return "None"
	}
	return r.puppet.title
}

func (r *Runtime) withPuppet(kinds string, run func(args []scripts.ScriptValue) (uint16, error)) command {
	return statement(kinds, func(args []scripts.ScriptValue) (uint16, error) {
		if r.puppet == nil {
			return statusNoPuppet, nil
		}
		return run(args)
	})
}

func (r *Runtime) puppetReader(kinds string, run func(args []scripts.ScriptValue) (scripts.ScriptValue, uint16)) value {
	return reader(kinds, func(args []scripts.ScriptValue) (scripts.ScriptValue, uint16, error) {
		if r.puppet == nil {
			return scripts.ScriptValue{}, statusNoPuppet, nil
		}
		result, status := run(args)
		return result, status, nil
	})
}

func (r *Runtime) openPuppet(name string) (uint16, error) {
	if r.puppet != nil {
		return statusNoPuppet, nil
	}
	file, status, err := r.find(name)
	if err != nil || status != 0 {
		return status, err
	}
	_, _ = r.setCursor("watch")
	if r.host.PuppetGrab {
		if err := r.closeUp(); err != nil {
			return 0, err
		}
	}
	if err := r.loadPuppet(file); err != nil {
		return 0, err
	}
	if len(r.puppet.file.Scripts) == 0 {
		return 0, nil
	}
	return r.send(fmt.Sprintf("sendtopuppet(%q,openpuppet())", r.puppet.file.Scripts[0].Name)), nil
}

func (r *Runtime) loadPuppet(file string) error {
	session := &puppetSession{name: file, picked: -1, previous: choicePanel{picked: -1}}
	var err error
	if session.header, err = r.resource(file, 0); err != nil {
		return err
	}
	if len(session.header) < puppetName+1 || len(session.header) < puppetName+1+int(session.header[puppetName]) {
		return fmt.Errorf("%s has a short header", file)
	}
	if session.bevels, err = r.resource(file, puppetBevels); err != nil {
		return err
	}
	if session.file, err = r.workspace.OpenPuppetFile(file); err != nil {
		return err
	}
	if session.speech, err = r.workspace.OpenPuppetSpeechTable(file); err != nil {
		return err
	}
	if session.puppet, err = render.OpenPuppet(r.workspace, file); err != nil {
		return err
	}
	session.title = string(session.header[puppetName+1 : puppetName+1+int(session.header[puppetName])])
	session.palette = append([]byte(nil), session.header[puppetPalette:puppetPalette+paletteBytes]...)
	r.puppet, r.puppetShow = session, true
	return nil
}

func (r *Runtime) closePuppet() (uint16, error) {
	session := r.puppet
	if session == nil {
		return statusNoPuppet, nil
	}
	if len(session.file.Scripts) > 0 {
		if status := r.send(fmt.Sprintf("sendtopuppet(%q,closepuppet())", session.file.Scripts[0].Name)); status != 0 || r.puppet != session {
			return status, nil
		}
	}
	r.puppet = nil
	r.redraw(redrawAll)
	return 0, session.puppet.Close()
}

func (r *Runtime) addChoice(args []scripts.ScriptValue) (uint16, error) {
	if len(r.puppet.choices) >= choiceLimit {
		return statusTooMany, nil
	}
	r.puppet.choices = append(r.puppet.choices, scripts.PuppetChoice{Text: args[0].Text, EventID: args[1].Int})
	return 0, nil
}

func (p *puppetSession) line(name string) (int, bool) {
	for index, entry := range p.speech.Entries {
		if equalName(entry.Name, name) {
			return index, true
		}
	}
	for index, entry := range p.speech.Entries {
		if equalName(string(entry.Subtitle), name) {
			return index, true
		}
	}
	return -1, false
}

// speak plays one line of the conversation; a skipped conversation stays silent.
func (r *Runtime) speak(name string) (uint16, error) {
	p := r.puppet
	if p == nil || !r.puppetShow {
		return statusNoPuppet, nil
	}
	index, found := p.line(name)
	if !found {
		if err := r.showSubtitle(name); err != nil {
			return 0, err
		}
		r.waitTicks(int32(len(name)/2 + unheardLinePause))
		return 0, nil
	}
	if len(p.lines) < rememberedLines {
		p.lines = append(p.lines, index)
	}
	if p.skipped {
		return 0, nil
	}
	return 0, r.speakLine(index)
}

// skipLine takes a pending key and marks the conversation skipped when it is the skip key.
func (r *Runtime) skipLine() bool {
	if key, found := r.input.take(eventKey); found && key.skips() {
		r.puppet.skipped = true
		return true
	}
	return false
}

func (r *Runtime) startVoice(resource uint32) (*audio.Player, error) {
	if r.options.Audio == nil {
		return nil, nil
	}
	data, err := r.resource(r.puppet.name, resource)
	if err != nil {
		return nil, err
	}
	sound, err := audio.DecodeNativeSoundResource(data)
	if err != nil {
		return nil, fmt.Errorf("%s voice %d: %w", r.puppet.name, resource, err)
	}
	return audio.NewNativePlaylist(r.options.Audio, []audio.NativeSound{sound}, []int{0}, -1)
}

// speakLine plays a line's voice and moves the face with it.
func (r *Runtime) speakLine(index int) error {
	line := r.puppet.speech.Entries[index]
	rows, err := r.puppet.puppet.CueTimeline(line.CueResource)
	if err != nil {
		return err
	}
	voice, err := r.startVoice(line.VoiceResource)
	if err != nil {
		return err
	}
	if voice != nil {
		defer voice.Close()
	}
	last := min(int(line.CueFrameLimit), len(rows)) - 1
	subtitle := r.host.PuppetParams[paramSubtitles] != 0 && line.HasSubtitle()
	if subtitle {
		if err := r.showSubtitle(line.SubtitleText()); err != nil {
			return err
		}
	}
	shown, start := -1, r.ticks()
	if err := r.drawCue(rows, -1, 0, subtitle); err != nil {
		return err
	}
	r.tracks.HaltVoice()
	if voice != nil {
		voice.Play()
	}
	shown, start = 0, r.ticks()
	for !r.skipLine() && voice != nil && voice.IsPlaying() {
		if row := min(int(r.ticks()-start)/2, last); row > shown {
			if err := r.drawCue(rows, shown, row, subtitle); err != nil {
				return err
			}
			shown = row
		}
		r.idle()
	}
	if shown < last {
		return r.drawCue(rows, shown, last, subtitle)
	}
	return nil
}

// drawCue draws the figure for a row of a line, over the area its rows since the last one touch.
func (r *Runtime) drawCue(rows []render.PuppetCueRow, last, row int, subtitle bool) error {
	if row < 0 || row >= len(rows) {
		return nil
	}
	area, p := puppetView, r.puppet
	if subtitle {
		area.Max.Y = subtitleTop
	}
	if last >= 0 {
		var touched image.Rectangle
		for index := last + 1; index <= row; index++ {
			touched = touched.Union(rows[index].Bounds)
		}
		if area = area.Intersect(touched); area.Empty() {
			return nil
		}
	}
	for slot, cue := range rows[row].Slots {
		if slot == puppetBackdropSlot && r.host.PuppetGrab {
			r.grabView(area)
			continue
		}
		if slot == puppetBackdropSlot && cue.Frame < 0 {
			r.canvas.Fill(area, 0)
			continue
		}
		resource, found := p.puppet.FrameResource(slot, int(cue.Frame))
		if !found {
			continue
		}
		sprite, err := r.sprite(p.name, resource)
		if err != nil {
			return err
		}
		r.canvas.Draw(sprite, cue.Position, area)
	}
	r.show(area)
	return r.present()
}

// grabView puts the open set's view behind the figure and gives the puppet the set's colours.
func (r *Runtime) grabView(area image.Rectangle) {
	if r.set == nil || r.setRect.Size() != puppetView.Size() {
		r.canvas.Fill(area, 0)
		return
	}
	r.canvas.Copy(r.setCanvas, area, area.Min)
	from, to := int(r.host.PuppetParams[paramPaletteFrom]), int(r.host.PuppetParams[paramPaletteTo])
	from, to = max(min(from, 256), 0), max(min(to, 256), 0)
	if from < to {
		copy(r.puppet.palette[from*8:to*8], r.set.Palette()[from*8:to*8])
	}
}

// drawPuppetRest draws the silent figure and the choices, as every pass does while a puppet is open.
func (r *Runtime) drawPuppetRest() error {
	p := r.puppet
	index, found := 0, false
	if r.host.PuppetBase != "" {
		index, found = p.line(r.host.PuppetBase)
	}
	if !found {
		index = 0
	}
	if index < len(p.speech.Entries) {
		rows, err := p.puppet.CueTimeline(p.speech.Entries[index].CueResource)
		if err != nil {
			return err
		}
		if err := r.drawCue(rows, -1, 0, false); err != nil {
			return err
		}
	}
	return r.drawChoices(choicePanel{p.choices, -1})
}

func (r *Runtime) drawChoices(panel choicePanel) error {
	r.canvas.Fill(choiceView, 0)
	sprite, err := r.sprite(r.puppet.name, r.puppet.speech.PanelResource)
	if err != nil {
		return err
	}
	r.canvas.Draw(sprite, panelAnchor, choiceView)
	face, err := render.DialogueFace()
	if err != nil {
		return err
	}
	for index, choice := range panel.choices {
		drawText(r.canvas, face, render.DialogueText(choice.Text), image.Pt(8, choiceTop+16+index*choiceHeight), byte(r.host.PuppetParams[paramTextInk]), choiceView)
	}
	r.show(choiceView)
	return r.present()
}

func choiceArea(index int) image.Rectangle {
	return image.Rect(0, choiceTop+index*choiceHeight, PlayWidth, choiceTop+(index+1)*choiceHeight)
}

// highlight frames a picked choice on the screen.
func (r *Runtime) highlight(index int) error {
	area := choiceArea(index).Add(image.Pt(PlayLeft, PlayTop))
	inner, ink := area.Inset(3), byte(r.host.PuppetParams[paramHighlight])
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			if !image.Pt(x, y).In(inner) {
				r.screen.Pixels[y*r.screen.Width+x] = ink
			}
		}
	}
	return r.present()
}

// say plays the player's own voice for a choice, when the puppet has one.
func (r *Runtime) say(text string) error {
	p := r.puppet
	if binary.LittleEndian.Uint16(p.header[puppetVoiced:]) == 0 || len(p.bevels) < bevelRows {
		return nil
	}
	for index := range int(binary.LittleEndian.Uint16(p.bevels[bevelCount:])) {
		at := bevelRows + index*bevelRowSize
		if at+bevelRowSize > len(p.bevels) {
			break
		}
		row := p.bevels[at : at+bevelRowSize]
		if name := row[0x108:]; !equalName(string(row[9:9+int(row[8])]), text) && !equalName(string(name[1:1+min(int(name[0]), len(name)-1)]), text) {
			continue
		}
		voice, err := r.startVoice(binary.LittleEndian.Uint32(row))
		if err != nil || voice == nil {
			return err
		}
		defer voice.Close()
		r.tracks.HaltVoice()
		voice.Play()
		r.wait(func() bool { return r.skipLine() || !voice.IsPlaying() })
		return nil
	}
	return nil
}

type idleLine struct {
	line        int
	least, span int32
	wait        int32
	since       uint32
}

func (r *Runtime) idleLines() (lines []*idleLine) {
	p := r.puppet
	if r.host.PuppetParams[paramNoIdle] != 0 {
		return nil
	}
	for index := range 4 {
		line, found := p.line(fmt.Sprintf("idle %d", index+1))
		if !found {
			continue
		}
		least := int32(binary.LittleEndian.Uint32(p.header[puppetIdleTimes+index*4:]))
		span := int32(binary.LittleEndian.Uint32(p.header[puppetIdleReach+index*4:])) - least
		lines = append(lines, &idleLine{line: line, least: least, span: span, wait: least + int32(r.random.Inclusive(uint32(max(span, 0)))), since: r.ticks()})
	}
	return lines
}

// puppetEvent waits for the player to pick a choice.
func (r *Runtime) puppetEvent(timeout int32) (int32, error) {
	p := r.puppet
	p.skipped = false
	defer func() {
		p.previous, p.lines = choicePanel{append([]scripts.PuppetChoice(nil), p.choices...), p.picked}, nil
	}()
	_, _ = r.setCursor("arrow")
	r.input.flush()
	if err := r.drawChoices(choicePanel{p.choices, -1}); err != nil {
		return 0, err
	}
	idles, until := r.idleLines(), r.ticks()+uint32(timeout)
	for {
		for _, idle := range idles {
			if int32(r.ticks()-idle.since) < idle.wait {
				continue
			}
			idle.wait = idle.least + int32(r.random.Inclusive(uint32(max(idle.span, 0))))
			if err := r.speakLine(idle.line); err != nil {
				return 0, err
			}
			idle.since = r.ticks()
			if p.skipped {
				return eventSkipped, nil
			}
		}
		if e, found := r.input.take(eventMouseDown | eventMouseUp | eventKey); found {
			if e.skips() {
				return eventSkipped, nil
			}
			if e.kind == eventMouseDown {
				if picked, err := r.choose(unpack(e.point)); err != nil || picked >= 0 {
					if err != nil {
						return 0, err
					}
					return p.choices[picked].EventID, nil
				}
			}
			continue
		}
		if timeout >= 0 && int32(r.ticks()-until) > 0 {
			return eventTimedOut, nil
		}
		r.idle()
	}
}

// choose handles a click: a choice is picked, and the figure repeats its last lines.
func (r *Runtime) choose(point image.Point) (int, error) {
	p := r.puppet
	if point.In(puppetView) && len(p.lines) > 0 {
		return -1, r.repeatLines()
	}
	for index := range p.choices {
		if !point.In(choiceArea(index)) {
			continue
		}
		p.picked = index
		_, _ = r.setCursor("watch")
		if err := r.highlight(index); err != nil {
			return 0, err
		}
		return index, r.say(p.choices[index].Text)
	}
	return -1, nil
}

func (r *Runtime) repeatLines() error {
	p := r.puppet
	p.skipped = false
	_, _ = r.setCursor("watch")
	if err := r.drawChoices(p.previous); err != nil {
		return err
	}
	if p.previous.picked >= 0 && p.previous.picked < len(p.previous.choices) {
		if err := r.highlight(p.previous.picked); err != nil {
			return err
		}
		if err := r.say(p.previous.choices[p.previous.picked].Text); err != nil {
			return err
		}
	}
	for _, line := range p.lines {
		if err := r.speakLine(line); err != nil {
			return err
		}
		if p.skipped {
			break
		}
	}
	_, _ = r.setCursor("arrow")
	if err := r.drawChoices(choicePanel{p.choices, -1}); err != nil {
		return err
	}
	p.skipped = false
	return nil
}

// showSubtitle writes a line in the strip under the figure.
func (r *Runtime) showSubtitle(text string) error {
	face, err := render.DialogueFace()
	if err != nil {
		return err
	}
	area := image.Rect(0, subtitleTop, PlayWidth, choiceTop)
	r.canvas.Fill(image.Rect(0, subtitleTop, PlayWidth-1, choiceTop-1), 255)
	for index, line := range render.DialogueLines(render.DialogueText(text), face) {
		drawText(r.canvas, face, line, image.Pt(8, 240+16*index), 0, area)
	}
	r.show(area)
	return r.present()
}
