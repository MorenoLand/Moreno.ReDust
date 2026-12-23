package game

import (
	"image"
	"sort"
	"strings"
	"time"

	"redust/render"
	"redust/save"
)

const (
	dialogWidth   = 296
	dialogRows    = 7
	dialogNameMax = 56
	caretMillis   = 500
	doubleClick   = 30
)

// dialog is a box over the frozen game, with an optional file list.
type dialog struct {
	view    render.DialogView
	files   []string
	name    string
	chooser bool
}

// dialogs shows the boxes scripts raise.
type dialogs struct {
	r       *Runtime
	pressed int
}

func (d *dialogs) Ask(caption, text string, buttons []string) (err error) {
	d.pressed, err = d.r.ask(caption, text, buttons)
	return err
}

func (d *dialogs) Answered() (int, bool) { return d.pressed, true }

func (r *Runtime) ask(caption, text string, buttons []string) (int, error) {
	lines, err := render.WrapDialogText(text, dialogWidth)
	if err != nil {
		return 0, err
	}
	return r.runDialog(&dialog{view: render.DialogView{Title: caption, Lines: lines, Buttons: buttons}})
}

// chooseFile lets the player name a saved game; found is false when they cancel.
func (r *Runtime) chooseFile(saving bool) (string, bool, error) {
	title, accept := "Open", "Open"
	if saving {
		title, accept = "Save As", "Save"
	}
	box := &dialog{chooser: true, name: r.lastSave}
	for {
		box.files = save.List(r.options.Saves)
		sort.Slice(box.files, func(i, j int) bool { return strings.ToLower(box.files[i]) < strings.ToLower(box.files[j]) })
		box.view = render.DialogView{Title: title, ShowInput: true, InputLabel: "File name:", ShowList: true, ListLabel: "Files in saves:", List: box.files, ListRows: dialogRows, ListSelected: -1, FilterNote: "Files of type: Saved games (.RTD)", Buttons: []string{accept, "Cancel"}}
		box.selectName()
		button, err := r.runDialog(box)
		if err != nil || button != 0 {
			return "", false, err
		}
		name, exists := save.CleanName(box.name), false
		if name == "" {
			if _, err := r.ask(title, "The file name is not valid.\nType a name for the saved game.", []string{"OK"}); err != nil {
				return "", false, err
			}
			continue
		}
		for _, file := range box.files {
			if strings.EqualFold(file, name) {
				exists, name = true, file
			}
		}
		switch {
		case saving && exists:
			if button, err := r.ask(title, name+".rtd already exists.\nDo you want to replace it?", []string{"Yes", "No"}); err != nil {
				return "", false, err
			} else if button != 0 {
				continue
			}
		case !saving && !exists:
			if _, err := r.ask(title, name+".rtd\nFile not found.\nPlease verify the correct file name was given.", []string{"OK"}); err != nil {
				return "", false, err
			}
			continue
		}
		r.lastSave = name
		return name, true, nil
	}
}

func (d *dialog) selectName() {
	d.view.ListSelected, d.view.Input = -1, d.name
	for index, name := range d.files {
		if strings.EqualFold(name, strings.TrimSpace(d.name)) {
			d.view.ListSelected = index
			d.view.ListTop = max(min(d.view.ListTop, index), index-dialogRows+1)
		}
	}
}

// runDialog keeps the box up until a button is picked and gives its index.
func (r *Runtime) runDialog(d *dialog) (int, error) {
	cursor := r.cursor.get()
	r.cursor.set(func(c *cursorState) { c.name, c.hidden = "arrow", false })
	defer r.cursor.set(func(c *cursorState) { *c = cursor })
	defer func() { _ = r.present() }()
	r.input.flush()
	r.boxes++
	defer func() { r.boxes-- }()
	d.view.Pressed = -1
	palette, err := render.PaletteStateFromRaw(r.palette)
	if err != nil {
		return 0, err
	}
	base := render.IndexedFrame{Width: ScreenWidth, Height: ScreenHeight, Pixels: r.screen.Pixels, Palette: palette.Colors()}
	start, clicked, clickedRow := time.Now(), uint32(0), -1
	for dirty := true; ; {
		if caret := d.chooser && time.Since(start).Milliseconds()/caretMillis%2 == 0; dirty || caret != d.view.Caret {
			d.view.Caret, dirty = caret, false
			frame, _, err := render.DrawDialog(base, d.view)
			if err != nil {
				return 0, err
			}
			r.publish(frame)
		}
		e, found := r.input.take(eventMouseDown | eventMouseUp | eventKey | eventRepeat)
		if !found {
			r.idle()
			continue
		}
		dirty = true
		layout := render.LayoutDialog(d.view, r.screen.Bounds())
		point := unpack(e.point).Add(image.Pt(PlayLeft, PlayTop))
		switch e.kind {
		case eventMouseDown:
			for index, area := range layout.Buttons {
				if point.In(area) {
					d.view.Pressed = index
				}
			}
			for row, area := range layout.Rows {
				if index := d.view.ListTop + row; point.In(area) && index < len(d.files) {
					d.name = d.files[index]
					d.selectName()
					if clickedRow == index && r.ticks()-clicked < doubleClick {
						return 0, nil
					}
					clickedRow, clicked = index, r.ticks()
				}
			}
			if point.In(layout.ScrollUp) {
				d.view.ListTop = max(d.view.ListTop-1, 0)
			} else if point.In(layout.ScrollDown) {
				d.view.ListTop = max(min(d.view.ListTop+1, len(d.files)-dialogRows), 0)
			}
		case eventMouseUp:
			if button := d.view.Pressed; button >= 0 {
				if d.view.Pressed = -1; point.In(layout.Buttons[button]) {
					return button, nil
				}
			}
		default:
			if button := d.key(e.key); button >= 0 {
				return button, nil
			}
		}
	}
}

// key edits the name or answers the button a key stands for.
func (d *dialog) key(key string) int {
	last := len(d.view.Buttons) - 1
	switch key {
	case keyEnter:
		return 0
	case keyEscape:
		return last
	case keyErase:
		d.name = d.name[:max(len(d.name)-1, 0)]
	case keyDelete:
		d.name = ""
	case keyUp, keyDown, keyPageUp, keyPageDown:
		if len(d.files) > 0 {
			step := map[string]int{keyUp: -1, keyDown: 1, keyPageUp: -dialogRows, keyPageDown: dialogRows}[key]
			d.name = d.files[max(min(d.view.ListSelected+step, len(d.files)-1), 0)]
		}
	default:
		if !d.chooser {
			for index, button := range d.view.Buttons {
				if last > 0 && strings.EqualFold(button[:1], key) {
					return index
				}
			}
		} else if len(key) == 1 && key >= " " && !strings.Contains(`<>:"/\|?*`, key) && len(d.name) < dialogNameMax {
			d.name += key
		}
	}
	if d.chooser {
		d.selectName()
	}
	return -1
}
