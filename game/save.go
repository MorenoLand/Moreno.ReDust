package game

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"redust/render"
	"redust/save"
	"redust/scripts"
)

func (r *Runtime) snapshot() (save.GameProgress, error) {
	globals, err := r.scripts.SnapshotGlobals()
	if err != nil {
		return save.GameProgress{}, err
	}
	pages, err := r.scripts.SnapshotContextPages()
	if err != nil {
		return save.GameProgress{}, err
	}
	props, loops, camera := r.props.Snapshot(), r.loops.Snapshot(), r.camera
	state := save.GameProgress{SetVisible: r.setVisible, Flat: r.flat, StageVisible: r.host.StageVisible != 0, Sources: map[string]string{}, Props: &props, Origins: map[string][2]string{}, Loops: &loops, Globals: globals, PuppetParams: r.host.PuppetParams, ContextPages: pages, Palette: append([]byte(nil), r.palette...), Interval: r.host.FrameInterval, Grab: r.host.PuppetGrab, Base: r.host.PuppetBase, KeyAborts: r.host.KeyAborts, Frames: r.passes, ActionMask: r.actionMask, Volumes: r.tracks.Volumes(), Looped: r.tracks.Loops()}
	if r.set != nil {
		state.Set, state.Camera = r.set.File(), &camera
	}
	if r.stage != nil {
		state.Stage = r.stage.Path
	}
	for _, cast := range r.casts {
		state.Casts = append(state.Casts, cast.Name)
	}
	for _, shop := range r.shops {
		state.Shops = append(state.Shops, shop.file)
	}
	for _, track := range r.tracks.Open() {
		state.Tracks = append(state.Tracks, track.File)
	}
	if r.refreshTheme(); r.themeTrack != nil {
		state.Theme = r.themeName
	}
	for index := 1; index <= r.actors.Count(); index++ {
		actor, _ := r.actors.At(index)
		state.Order = append(state.Order, actor.Name)
	}
	state.Actors = r.actors.Snapshot(state.Order)
	for _, name := range state.Order {
		actor, _ := r.actors.Lookup(name)
		if source := r.actorSources[actor].record.Name; !equalName(source, name) {
			state.Sources[strings.ToLower(name)] = source
		}
	}
	for name, source := range r.propSources {
		if !equalName(source.definition.Name, name) {
			state.Origins[name] = [2]string{source.shop, source.definition.Name}
		}
	}
	return state, nil
}

func (r *Runtime) saveGame(game string) (uint16, error) {
	if r.puppet != nil {
		return statusNoPuppet, nil
	}
	name, chosen, err := r.chooseFile(true)
	if err != nil || !chosen {
		return 0, err
	}
	state, err := r.snapshot()
	if err == nil {
		err = save.Write(save.Path(r.options.Saves, name), game, state, slices.Concat(state.Tracks, state.Casts, state.Shops))
	}
	if err != nil {
		_, err = r.ask("SaveGame", err.Error(), []string{"OK"})
	}
	return 0, err
}

func (r *Runtime) openGame(game string) (uint16, error) {
	if r.puppet != nil {
		return statusNoPuppet, nil
	}
	name, chosen, err := r.chooseFile(false)
	if err != nil || !chosen {
		return 0, err
	}
	if err := r.Load(save.Path(r.options.Saves, name), game); err != nil {
		if errors.Is(err, save.ErrNotSavedGame) || errors.Is(err, save.ErrDifferentVersion) || errors.Is(err, os.ErrNotExist) {
			_, err = r.ask("Open", err.Error(), []string{"OK"})
		}
		return 0, err
	}
	return scripts.ScriptStatusInterrupted, nil
}

// Load replaces the running game with a saved one; an empty game name skips the title check.
func (r *Runtime) Load(path, game string) error {
	state, err := save.Read(path, game)
	if err != nil {
		return err
	}
	if state.Set != "" && !strings.Contains(state.Set, ".") {
		state.Set = "DATA/" + strings.ToUpper(state.Set) + ".SET"
	}
	if err := r.restore(state); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if state.Current() {
		r.setPalette(state.Palette)
	} else if r.set != nil {
		r.setPalette(r.set.Palette())
		for _, message := range []string{"sendtoset(openset())", "sendtoflat(currentflat(),openflat())"} {
			if status := r.send(message); status != 0 {
				r.fail("%s after opening a saved game: status %#x", message, status)
			}
		}
	}
	return r.present()
}

func (r *Runtime) restore(state save.GameProgress) error {
	if _, err := r.blackScreen(); err != nil {
		return err
	}
	if err := r.closeFiles(); err != nil {
		return err
	}
	if err := r.scripts.RestoreGlobals(state.Globals); err != nil {
		return err
	}
	if err := r.scripts.RestoreContextPages(state.ContextPages); err != nil {
		return err
	}
	for _, file := range state.Tracks {
		if err := r.tracks.OpenTrack(file); err != nil {
			return err
		}
	}
	for name, level := range state.Volumes {
		r.tracks.SetVolume(name, int(level))
	}
	for _, name := range state.Looped {
		r.tracks.SoundLoop(name, true)
	}
	if err := r.restoreActors(state); err != nil {
		return err
	}
	if err := r.restoreProps(state); err != nil {
		return err
	}
	if state.Loops != nil {
		if err := r.loops.Restore(*state.Loops); err != nil {
			return err
		}
	}
	r.host.FrameInterval, r.host.PuppetGrab, r.host.PuppetBase, r.host.KeyAborts = state.Interval, state.Grab, state.Base, state.KeyAborts
	r.host.PuppetParams = state.PuppetParams
	if r.passes, r.actionMask, r.host.StageVisible = state.Frames, state.ActionMask, 0; state.StageVisible {
		r.host.StageVisible = 1
	}
	if state.Stage != "" {
		stage, err := r.workspace.OpenStage(state.Stage)
		if err != nil {
			return err
		}
		stage.Path, r.stage = state.Stage, stage
		if err := r.showFlat(state.Flat); err != nil {
			return err
		}
	}
	if state.Set != "" {
		if err := r.restoreSet(state); err != nil {
			return err
		}
	}
	if state.Theme != "" {
		if _, err := r.playTheme(state.Theme); err != nil {
			return err
		}
	}
	r.input.flush()
	r.redraw(redrawAll)
	return nil
}

func (r *Runtime) restoreSet(state save.GameProgress) error {
	set, err := r.workspace.OpenSet(state.Set)
	if err != nil {
		return err
	}
	r.showSet(set)
	r.resetCamera()
	r.camera = render.NativeCamera{Pullback: int16(set.CameraPullback()), Height: int16(set.CameraHeight()), Progress: -1}
	x, y, direction := state.Point[0], state.Point[1], state.Point[2]
	if state.Camera != nil {
		x, y, direction = state.Camera.Dest[0], state.Camera.Dest[1], state.Camera.DestDir
	}
	if err := r.place(x, y, direction); err != nil {
		return err
	}
	r.setVisible = state.SetVisible
	return nil
}

func (r *Runtime) restoreActors(state save.GameProgress) error {
	known := map[string]actorSource{}
	for _, file := range state.Casts {
		cast, err := r.workspace.OpenCast(file)
		if err != nil {
			return err
		}
		r.casts = append(r.casts, cast)
		for _, source := range cast.Actors {
			known[strings.ToLower(source.Name)] = actorSource{cast: cast, record: source}
		}
		if len(state.Order) == 0 {
			r.addActors(cast)
		}
	}
	names := state.Order
	if len(names) == 0 {
		names = slices.Sorted(maps.Keys(state.Sources))
	}
	for _, name := range names {
		key := strings.ToLower(name)
		from := key
		if source, found := state.Sources[key]; found {
			from = strings.ToLower(source)
		}
		source, found := known[from]
		if !found {
			return fmt.Errorf("saved actor %q has no cast", name)
		}
		actor := newActor(source)
		actor.Name = name
		r.actors.Add(actor)
		r.actorSources[actor] = source
	}
	for name := range state.Actors {
		if _, status := r.actors.Lookup(name); status != 0 {
			delete(state.Actors, name)
		}
	}
	return r.actors.Restore(state.Actors)
}

func (r *Runtime) restoreProps(state save.GameProgress) error {
	for _, file := range state.Shops {
		shop, err := r.loadShop(file)
		if err != nil {
			return err
		}
		r.addShop(shop)
		for _, name := range shop.archive.ListNames() {
			key := strings.ToLower(name)
			if _, found := r.propSources[key]; !found {
				definition, _ := shop.archive.Definition(name)
				r.propSources[key] = propSource{shop: shop.name, definition: definition}
			}
		}
	}
	for name, origin := range state.Origins {
		shop, index := r.shopNamed(origin[0])
		if index < 0 {
			return fmt.Errorf("saved prop %q has no shop", name)
		}
		definition, found := shop.archive.Definition(origin[1])
		if !found {
			return fmt.Errorf("saved prop %q has no definition %q", name, origin[1])
		}
		r.propSources[name] = propSource{shop: shop.name, definition: definition}
	}
	if state.Props == nil {
		return nil
	}
	r.props.Restore(*state.Props)
	for name, owner := range state.Owners {
		if prop, found := r.props.Lookup(name); found {
			prop.Owner = owner
		}
	}
	for _, name := range r.props.TableNames() {
		if _, found := r.propSources[strings.ToLower(name)]; !found {
			r.props.Delete(name)
		}
	}
	return nil
}

// closeFiles drops everything open without telling the scripts.
func (r *Runtime) closeFiles() (err error) {
	r.haltTheme()
	r.tracks.HaltSound()
	r.tracks.HaltVoice()
	r.tracks.Close()
	for _, shop := range r.shops {
		err = errors.Join(err, shop.archive.Close())
	}
	if r.stage != nil {
		err = errors.Join(err, r.stage.Close())
	}
	if r.set != nil {
		err = errors.Join(err, r.set.Close())
	}
	for _, name := range r.actors.Names() {
		r.actors.Remove(name)
	}
	r.stage, r.set, r.setViews, r.casts, r.shops, r.host.Shops = nil, nil, nil, nil, nil, nil
	r.actorSources, r.propSources, r.drawn = map[*scripts.ActorRecord]actorSource{}, map[string]propSource{}, map[any]drawnSprite{}
	r.props.Restore(scripts.ScriptPropsState{})
	_ = r.loops.Restore(scripts.LoopSchedulerState{})
	return err
}

func newActor(source actorSource) *scripts.ActorRecord {
	poses := make([]string, len(source.record.Poses))
	for index, pose := range source.record.Poses {
		poses[index] = pose.Name
	}
	return scripts.NewCastActorRecord(source.cast.ScriptName, source.record.Name, source.record.Selector, source.record.Location, source.record.Script, poses)
}
