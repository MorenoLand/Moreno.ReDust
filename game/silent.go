package game

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"

	"redust/scripts/native"
)

// silentAction is one step of a replay.
type silentAction struct {
	Type         string         `json:"type"`
	Key          string         `json:"key,omitempty"`
	X            *int           `json:"x,omitempty"`
	Y            *int           `json:"y,omitempty"`
	Milliseconds uint32         `json:"milliseconds,omitempty"`
	Path         string         `json:"path,omitempty"`
	Text         string         `json:"text,omitempty"`
	Expect       map[string]any `json:"expect,omitempty"`
}

var silentKeys = map[string]string{"Escape": keyEscape, "Space": " ", "Period": ".", "ArrowUp": keyUp, "ArrowDown": keyDown, "ArrowLeft": keyLeft, "ArrowRight": keyRight, "Enter": keyEnter, "Backspace": keyErase, "Delete": keyDelete, "PageUp": keyPageUp, "PageDown": keyPageDown}

var errReplayDone = errors.New("replay done")

// replay feeds a script of actions to the running game, one frame of clock per step.
type replay struct {
	r       *Runtime
	actions []silentAction
	at      int
	until   uint32
	waiting bool
	lifting bool
}

// PlaySilent runs the game without a window or sound, driven by a file of actions.
func (r *Runtime) PlaySilent(path string, begin func() (loaded bool, err error)) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open replay: %w", err)
	}
	defer file.Close()
	var script struct {
		Start   string         `json:"start"`
		Actions []silentAction `json:"actions"`
	}
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&script); err != nil {
		return fmt.Errorf("decode replay: %w", err)
	}
	if _, err := decoder.Token(); err != io.EOF || len(script.Actions) == 0 {
		return fmt.Errorf("a replay is one object with actions")
	}
	for index, action := range script.Actions {
		if err := action.validate(); err != nil {
			return fmt.Errorf("replay action %d: %w", index+1, err)
		}
	}
	if script.Start != "" {
		script.Actions = append(startActions(script.Start), script.Actions...)
	}
	run := &replay{r: r, actions: script.Actions}
	if os.Getenv("REDUST_SCRIPT_TRACE") != "" {
		r.scripts.Trace = func() { fmt.Fprintln(os.Stderr, "statement", r.scripts.Site()) }
	}
	r.step = run.step
	if err := r.Run(begin); err != errReplayDone {
		if err == nil && run.at == len(run.actions)-1 && run.actions[run.at].Type == "quit" {
			return nil
		}
		if err == nil {
			err = fmt.Errorf("the game ended at replay action %d of %d", run.at+1, len(run.actions))
		}
		return err
	}
	return nil
}

// startActions skip the opening movies and set the replay's scene with script lines.
func startActions(lines string) []silentAction {
	skip := func(movie string) []silentAction {
		return []silentAction{{Type: "wait_until", Milliseconds: 5000, Expect: map[string]any{"movie": movie}}, {Type: "wait", Milliseconds: 100}, {Type: "key", Key: "Escape"}}
	}
	actions := append(skip("intro.mov"), skip("intro2.mov")...)
	return append(actions, silentAction{Type: "wait_until", Milliseconds: 20000, Expect: map[string]any{"running": false}}, silentAction{Type: "script", Text: lines}, silentAction{Type: "wait_until", Milliseconds: 60000, Expect: map[string]any{"running": false}})
}

func (p *replay) step() error {
	native.AdvanceVirtualTick()
	in := &p.r.input
	if p.lifting {
		p.lifting = false
		in.press(false)
		return nil
	}
	for {
		if p.at == len(p.actions) {
			return errReplayDone
		}
		action := p.actions[p.at]
		if action.X != nil {
			in.move(image.Pt(*action.X, *action.Y))
		}
		if !p.waiting && os.Getenv("REDUST_SILENT_TRACE") != "" {
			fmt.Fprintf(os.Stderr, "silent-trace %d action=%d type=%s site=%s%s\n", native.NativeTickMilliseconds(), p.at+1, action.Type, p.r.scripts.Site(), p.r.watched(os.Getenv("REDUST_SILENT_WATCH")))
		}
		spent, err := true, error(nil)
		switch action.Type {
		case "key":
			key := silentKeys[action.Key]
			if key == "" {
				key = strings.ToLower(action.Key)
			}
			in.typeKey(key, false, false)
		case "type":
			for _, char := range action.Text {
				in.typeKey(string(char), false, false)
			}
		case "hold", "release":
			in.hold(action.Key, action.Type == "hold")
		case "menu":
			in.typeKey(action.Key, false, true)
		case "script":
			p.r.queued = append(p.r.queued, action.Text)
		case "mouse_down", "mouse_up":
			in.press(action.Type == "mouse_down")
		case "click":
			in.press(true)
			p.lifting = true
		case "choose":
			index := slices.IndexFunc(p.r.choiceTexts(), func(choice string) bool {
				return strings.Contains(strings.ToLower(choice), strings.ToLower(action.Text))
			})
			if !p.waiting {
				p.waiting, p.until = true, native.NativeTickMilliseconds()+action.Milliseconds
			}
			if index < 0 && int32(native.NativeTickMilliseconds()-p.until) < 0 {
				return nil
			}
			if p.waiting = false; index < 0 {
				err = fmt.Errorf("no choice %q in %q", action.Text, p.r.choiceTexts())
				break
			}
			area := choiceArea(index)
			in.move(area.Min.Add(area.Size().Div(2)))
			in.press(true)
			p.lifting = true
		case "wait", "wait_until", "quit":
			now := native.NativeTickMilliseconds()
			if !p.waiting {
				p.waiting, p.until = true, now+action.Milliseconds
			}
			mismatch := error(nil)
			if action.Type == "wait_until" {
				mismatch = compareState(p.r.State(), action.Expect, "state")
			}
			if action.Type == "quit" {
				mismatch = errors.New("the game is still running")
			}
			if late := int32(now-p.until) >= 0; action.Type == "wait" && !late || mismatch != nil && !late {
				return nil
			}
			if p.waiting = false; mismatch != nil {
				err = fmt.Errorf("timed out: %w", mismatch)
			}
		case "snapshot":
			err, spent = p.r.WritePicture(action.Path), false
		case "assert":
			err, spent = compareState(p.r.State(), action.Expect, "state"), false
		}
		if err != nil {
			return fmt.Errorf("replay action %d (%s): %w", p.at+1, action.Type, err)
		}
		if p.at++; spent {
			return nil
		}
	}
}

func (a silentAction) validate() error {
	switch a.Type {
	case "key":
		if silentKeys[a.Key] == "" && len(a.Key) != 1 {
			return fmt.Errorf("unknown key %q", a.Key)
		}
	case "hold", "release", "menu":
		if a.Key == "" {
			return fmt.Errorf("%s requires a key", a.Type)
		}
	case "type", "script", "choose":
		if a.Text == "" {
			return fmt.Errorf("%s requires text", a.Type)
		}
	case "mouse_down", "mouse_up", "mouse_move", "click":
		if a.X == nil || a.Y == nil {
			return fmt.Errorf("%s requires x and y", a.Type)
		}
	case "wait", "wait_until", "quit":
		if a.Milliseconds > 600000 || a.Type == "wait_until" && a.Expect == nil {
			return fmt.Errorf("%s requires at most 600000 milliseconds and wait_until an expect object", a.Type)
		}
	case "snapshot":
		if relative, err := filepath.Rel("bin", a.Path); err != nil || strings.HasPrefix(relative, "..") || !strings.EqualFold(filepath.Ext(a.Path), ".png") {
			return fmt.Errorf("a snapshot must be a PNG inside bin")
		}
	case "assert":
		if a.Expect == nil {
			return fmt.Errorf("assert requires an expect object")
		}
	default:
		return fmt.Errorf("unknown action %q", a.Type)
	}
	return nil
}

// State is what a replay can check.
func (r *Runtime) State() map[string]any {
	globals, props, actors := map[string]any{}, map[string]any{}, map[string]any{}
	if variables, err := r.scripts.SnapshotGlobals(); err == nil {
		for _, variable := range variables {
			if globals[variable.Name] = variable.Int; variable.Kind == 3 {
				globals[variable.Name] = variable.Text
			}
		}
	}
	for _, name := range r.props.TableNames() {
		if prop, found := r.props.Lookup(name); found {
			props[strings.ToLower(name)] = *prop
		}
	}
	for _, name := range r.actors.Names() {
		if actor, status := r.actors.Lookup(name); status == 0 {
			actors[strings.ToLower(name)] = *actor
		}
	}
	return map[string]any{"scriptGlobals": globals, "scriptProps": props, "scriptActors": actors, "set": strings.ToLower(r.currentSet()), "scene": strings.ToLower(r.sceneName()), "direction": r.direction(), "stage": strings.ToLower(r.stageName()), "flat": strings.ToLower(r.flatName(r.flat)), "puppet": strings.ToLower(r.puppetName()), "choices": r.choiceTexts(), "movie": strings.ToLower(r.movieName), "movieFrame": r.movieFrame, "theme": strings.ToLower(r.themeName), "cursor": r.cursor.get().name, "boxes": r.boxes, "running": r.running || len(r.queued) > 0, "failures": len(r.Failures)}
}

// watched lists the state at dotted paths, separated by commas; without any it shows where the game is.
func (r *Runtime) watched(paths string) (text string) {
	if paths == "" {
		paths = "set,scene,direction,flat,puppet,movie"
	}
	state := r.State()
	for _, path := range strings.Split(paths, ",") {
		value, found := any(state), true
		for _, key := range strings.Split(path, ".") {
			if value, found = stateValue(value, key); !found {
				break
			}
		}
		text += fmt.Sprintf(" %s=%v", path, value)
	}
	return text
}

func (r *Runtime) choiceTexts() []string {
	texts := []string{}
	if r.puppet != nil {
		for _, choice := range r.puppet.choices {
			texts = append(texts, choice.Text)
		}
	}
	return texts
}

// WritePicture saves the picture on the screen as a PNG.
func (r *Runtime) WritePicture(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	picture := image.NewRGBA(image.Rect(0, 0, ScreenWidth, ScreenHeight))
	if _, err := r.copyPicture(picture.Pix, 0); err != nil {
		return err
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(file, picture); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func compareState(actual, expected any, path string) error {
	if expectedMap, ok := expected.(map[string]any); ok {
		keys := make([]string, 0, len(expectedMap))
		for key := range expectedMap {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			actualValue, exists := stateValue(actual, key)
			if !exists {
				return fmt.Errorf("%s.%s is absent", path, key)
			}
			if err := compareState(actualValue, expectedMap[key], path+"."+key); err != nil {
				return err
			}
		}
		return nil
	}
	if expectedSlice, ok := expected.([]any); ok {
		actualSlice := reflect.ValueOf(actual)
		if !actualSlice.IsValid() || actualSlice.Kind() != reflect.Slice && actualSlice.Kind() != reflect.Array || actualSlice.Len() != len(expectedSlice) {
			return fmt.Errorf("%s mismatch: expected %#v, got %#v", path, expected, actual)
		}
		for index, expectedValue := range expectedSlice {
			if err := compareState(actualSlice.Index(index).Interface(), expectedValue, fmt.Sprintf("%s[%d]", path, index)); err != nil {
				return err
			}
		}
		return nil
	}
	if expectedNumber, ok := stateNumber(expected); ok {
		actualNumber, actualIsNumber := stateNumber(actual)
		if actualIsNumber && actualNumber == expectedNumber {
			return nil
		}
	} else if reflect.DeepEqual(actual, expected) {
		return nil
	}
	return fmt.Errorf("%s mismatch: expected %#v, got %#v", path, expected, actual)
}

func stateValue(value any, key string) (any, bool) {
	mapValue := reflect.ValueOf(value)
	for mapValue.IsValid() && mapValue.Kind() == reflect.Pointer && !mapValue.IsNil() {
		mapValue = mapValue.Elem()
	}
	if mapValue.IsValid() && mapValue.Kind() == reflect.Struct {
		// Struct state is addressed by its JSON field names, as saved.
		for index := 0; index < mapValue.NumField(); index++ {
			field := mapValue.Type().Field(index)
			if !field.IsExported() {
				continue
			}
			name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			if name == "" {
				name = field.Name
			}
			if strings.EqualFold(name, key) {
				return mapValue.Field(index).Interface(), true
			}
		}
		return nil, false
	}
	if !mapValue.IsValid() || mapValue.Kind() != reflect.Map || mapValue.IsNil() || mapValue.Type().Key().Kind() != reflect.String {
		return nil, false
	}
	mapKey := reflect.ValueOf(key)
	if !mapKey.Type().AssignableTo(mapValue.Type().Key()) {
		if !mapKey.Type().ConvertibleTo(mapValue.Type().Key()) {
			return nil, false
		}
		mapKey = mapKey.Convert(mapValue.Type().Key())
	}
	mapEntry := mapValue.MapIndex(mapKey)
	if !mapEntry.IsValid() {
		return nil, false
	}
	return mapEntry.Interface(), true
}

func stateNumber(value any) (float64, bool) {
	number := reflect.ValueOf(value)
	if !number.IsValid() {
		return 0, false
	}
	switch number.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(number.Int()), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return float64(number.Uint()), true
	case reflect.Float32, reflect.Float64:
		return number.Float(), true
	default:
		return 0, false
	}
}
