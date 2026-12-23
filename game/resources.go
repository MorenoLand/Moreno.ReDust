package game

import (
	"encoding/binary"
	"fmt"
	"image"
	"strings"

	"redust/assets"
	"redust/render"
	"redust/scripts"
)

type scriptKey struct {
	file     string
	resource uint32
}

type spriteKey struct {
	file     string
	resource uint32
}

type openShop struct {
	file, name string
	script     uint32
	archive    *assets.PropArchive
}

type actorSource struct {
	cast   assets.Cast
	record assets.CastActor
}

type propSource struct {
	shop       string
	definition assets.PropDefinition
}

func equalName(a, b string) bool { return strings.EqualFold(a, b) }

func pascal(name []byte) string {
	if len(name) == 0 {
		return ""
	}
	return string(name[1:])
}

func (r *Runtime) cache(file string) (*assets.ResourceCache, error) {
	if cache, found := r.caches[file]; found {
		return cache, nil
	}
	cache, err := r.workspace.OpenResourceCache(file)
	if err == nil {
		r.caches[file] = cache
	}
	return cache, err
}

func (r *Runtime) resource(file string, index uint32) ([]byte, error) {
	cache, err := r.cache(file)
	if err != nil {
		return nil, err
	}
	lease, err := cache.Acquire(index)
	if err != nil {
		return nil, fmt.Errorf("%s resource %d: %w", file, index, err)
	}
	defer lease.Close()
	data, err := lease.Bytes()
	return append([]byte(nil), data...), err
}

func (r *Runtime) program(file string, resource uint32) (*scripts.Program, error) {
	key := scriptKey{file, resource}
	if program, found := r.programs[key]; found || resource == 0 {
		return program, nil
	}
	data, err := r.resource(file, resource)
	if err != nil {
		return nil, err
	}
	program, err := scripts.ParseProgram(data)
	if err != nil {
		return nil, fmt.Errorf("%s script %d: %w", file, resource, err)
	}
	r.programs[key] = &program
	return &program, nil
}

func (r *Runtime) sprite(file string, resource uint32) (*render.Sprite, error) {
	key := spriteKey{file, resource}
	if sprite, found := r.sprites[key]; found {
		return sprite, nil
	}
	data, err := r.resource(file, resource)
	if err != nil {
		return nil, err
	}
	sprite, err := render.DecodeSprite(data)
	if err != nil {
		return nil, fmt.Errorf("%s picture %d: %w", file, resource, err)
	}
	r.sprites[key] = sprite
	return sprite, nil
}

func (r *Runtime) view(file, name string, resource uint32) (assets.PropView, error) {
	key := spriteKey{file, resource}
	if view, found := r.views[key]; found {
		return view, nil
	}
	data, err := r.resource(file, resource)
	if err != nil {
		return assets.PropView{}, err
	}
	view, err := assets.ParseView(resource, name, data, ^uint32(0))
	if err != nil {
		return assets.PropView{}, fmt.Errorf("%s view %q: %w", file, name, err)
	}
	r.views[key] = view
	return view, nil
}

// find resolves a script's file name through the search paths; status is non-zero when it is absent.
func (r *Runtime) find(name string) (string, uint16, error) {
	resolved := ""
	resolution, status, err := scripts.ResolveStageFileInPrefixes(name, r.scripts.StagePrefix, func(candidate string) (bool, bool) {
		asset, err := assets.ResolveAssetName(candidate)
		if err != nil || !r.workspace.HasAsset(strings.ToUpper(asset)) {
			return false, false
		}
		resolved = strings.ToUpper(asset)
		return true, true
	})
	_ = resolution
	return resolved, status, err
}

func (r *Runtime) currentSet() string {
	if r.set == nil {
		return ""
	}
	return r.set.Name()
}

func (r *Runtime) star(set, name string) ([3]int16, bool) {
	if r.set == nil || !strings.EqualFold(set, r.set.Name()) {
		return [3]int16{}, false
	}
	position, found, err := r.set.ResolveLocation(name)
	return position, err == nil && found
}

func (r *Runtime) openSet(name string) (uint16, error) {
	if r.set != nil {
		return scripts.StatusNoActiveSet, nil
	}
	file, status, err := r.find(name)
	if err != nil || status != 0 {
		return status, err
	}
	set, err := r.workspace.OpenSet(file)
	if err != nil {
		return 0, err
	}
	start, err := set.StartPoint()
	if err != nil {
		return 0, err
	}
	r.showSet(set)
	r.camera = render.NativeCamera{Pullback: int16(set.CameraPullback()), Height: int16(set.CameraHeight()), Progress: -1}
	r.resetCamera()
	r.input.flush()
	for index := 1; index <= r.actors.Count(); index++ {
		if actor, _ := r.actors.At(index); actor.Placed {
			if position, found := r.star(actor.Set, actor.Star); found {
				actor.Position = position
			}
		}
	}
	for _, name := range r.props.TableNames() {
		if prop, _ := r.props.Lookup(name); prop.Projected {
			if position, found := r.star(prop.Set, prop.Star); found {
				prop.X, prop.Y, prop.Z = int32(position[0]), int32(position[1]), int32(position[2])
			}
		}
	}
	if err := r.place(start[0], start[1], start[2]); err != nil {
		return 0, err
	}
	for _, message := range []func() string{r.setSource("openset()"), r.floorSource("openfloor()"), r.sceneSource("openscene()")} {
		if status := r.whileSame(message); status != 0 {
			return status, nil
		}
	}
	return 0, nil
}

func (r *Runtime) showSet(set *assets.Set) {
	r.set, r.setViews, r.setVisible = set, set.Views(), true
	top, left, width, height := set.PointerExtent()
	r.setRect = image.Rect(int(left), int(top), int(left)+int(width), int(top)+int(height))
	r.setCanvas, r.setMask = render.NewSurface(int(width), int(height)), nil
}

func (r *Runtime) setSource(message string) func() string {
	return func() string { return "sendtoset(" + message + ")" }
}

func (r *Runtime) sceneSource(message string) func() string {
	return func() string { return fmt.Sprintf("sendtoscene(%q,%s)", r.sceneName(), message) }
}

func (r *Runtime) floorSource(message string) func() string {
	return func() string {
		view, found := r.cellView()
		if !found {
			return ""
		}
		return fmt.Sprintf("sendtofloor(%d,%s)", int16(view.ReferenceIndex), message)
	}
}

// whileSame sends one set message and reports a stop once the player has left the cell or the set.
func (r *Runtime) whileSame(source func() string) uint16 {
	text := source()
	if text == "" {
		return 0
	}
	set, cell := r.set, r.playerCell()
	status := r.send(text)
	if status == 0 && (r.set != set || r.playerCell() != cell) {
		return stopQuietly
	}
	return status
}

const stopQuietly uint16 = 0xffff

func quiet(status uint16) uint16 {
	if status == stopQuietly {
		return 0
	}
	return status
}

func (r *Runtime) closeSet() (uint16, error) {
	if r.set == nil {
		return scripts.StatusNoActiveSet, nil
	}
	set := r.set
	for _, message := range []func() string{r.setSource("closeset()"), r.floorSource("closefloor()"), r.sceneSource("closescene()")} {
		if status := r.whileSame(message); status != 0 {
			return quiet(status), nil
		}
	}
	if r.set != set {
		return 0, nil
	}
	r.set, r.setViews = nil, nil
	r.redraw(redrawSet)
	r.resetCamera()
	return 0, set.Close()
}

func (r *Runtime) playerCell() [2]int16 {
	return [2]int16{r.camera.Point[0] >> 8, r.camera.Point[1] >> 8}
}

func (r *Runtime) cellAt(row, column int16) (assets.SetView, bool) {
	for _, view := range r.setViews {
		if int16(view.SceneID) == row && int16(view.DirectionID) == column {
			return view, true
		}
	}
	return assets.SetView{}, false
}

func (r *Runtime) cellView() (assets.SetView, bool) {
	cell := r.playerCell()
	return r.cellAt(cell[1], cell[0])
}

func (r *Runtime) sceneView(name string) (assets.SetView, bool) {
	for _, view := range r.setViews {
		if strings.EqualFold(pascal(view.Name), name) {
			return view, true
		}
	}
	return assets.SetView{}, false
}

func (r *Runtime) sceneName() string {
	if r.set == nil {
		return "None"
	}
	view, _ := r.cellView()
	return pascal(view.Name)
}

func (r *Runtime) sceneMessage(message string) uint16 { return r.send(r.sceneSource(message)()) }

func (r *Runtime) stageName() string {
	if r.stage == nil {
		return "None"
	}
	return pascal(r.stage.Name)
}

func (r *Runtime) flatName(index int) string {
	if r.stage == nil || index < 0 || index >= len(r.stage.Scenes) {
		return "None"
	}
	return pascal(r.stage.Scenes[index].Name)
}

func (r *Runtime) flatIndex(name string) (int, bool) {
	if r.stage != nil {
		for index, scene := range r.stage.Scenes {
			if strings.EqualFold(pascal(scene.Name), name) {
				return index, true
			}
		}
	}
	return 0, false
}

func (r *Runtime) openStage(name string) (uint16, error) {
	if r.stage != nil {
		return scripts.StatusNoActiveStage, nil
	}
	file, status, err := r.find(name)
	if err != nil || status != 0 {
		return status, err
	}
	stage, err := r.workspace.OpenStage(file)
	if err != nil {
		return 0, err
	}
	stage.Path = file
	r.stage, r.host.StageVisible = stage, 1
	if err := r.showFlat(0); err != nil {
		return 0, err
	}
	flat := r.flat
	if status := r.send("sendtostage(openstage())"); status != 0 || r.stage != stage || r.flat != flat {
		return status, nil
	}
	return r.flatMessage("openflat()"), nil
}

func (r *Runtime) flatMessage(message string) uint16 {
	return r.send(fmt.Sprintf("sendtoflat(%q,%s)", r.flatName(r.flat), message))
}

func (r *Runtime) closeStage() (uint16, error) {
	if r.stage == nil {
		return scripts.StatusNoActiveStage, nil
	}
	stage, flat := r.stage, r.flat
	if status := r.send("sendtostage(closestage())"); status != 0 || r.stage != stage {
		return status, nil
	}
	if r.flat == flat {
		if status := r.flatMessage("closeflat()"); status != 0 || r.stage != stage {
			return status, nil
		}
	}
	r.stage = nil
	r.flatCanvas.Fill(playArea, 0)
	r.redraw(redrawAll)
	return 0, stage.Close()
}

// showFlat draws a flat's picture on the stage canvas.
func (r *Runtime) showFlat(index int) error {
	if r.stage == nil {
		return nil
	}
	index = max(min(index, len(r.stage.Scenes)-1), 0)
	if r.host.StageVisible != 0 {
		data, err := r.resource(r.stage.Path, r.stage.Scenes[index].Fields[1])
		if err != nil {
			return err
		}
		picture, err := render.DecodeMoviePixels(data, nil)
		if err != nil {
			return fmt.Errorf("flat %q: %w", r.flatName(index), err)
		}
		r.flatCanvas.Copy(packed(picture), playArea, image.Point{})
	}
	r.flat = index
	r.redraw(redrawAll)
	return nil
}

func (r *Runtime) gotoFlat(target scripts.ScriptValue) (uint16, error) {
	if r.stage == nil {
		return scripts.StatusNoActiveStage, nil
	}
	index := int(target.Int) - 1
	if target.Kind == 3 {
		found := false
		if index, found = r.flatIndex(target.Text); !found {
			return scripts.StatusNameNotFound, nil
		}
	} else if target.Kind != 4 {
		return scripts.ScriptStatusWrongType, nil
	}
	stage, flat := r.stage, r.flat
	if status := r.flatMessage("closeflat()"); status != 0 || r.stage != stage || r.flat != flat {
		return status, nil
	}
	if err := r.showFlat(index); err != nil {
		return 0, err
	}
	return r.flatMessage("openflat()"), nil
}

func (r *Runtime) setStageVisible(visible bool) error {
	if r.host.StageVisible = 0; visible {
		r.host.StageVisible = 1
		return r.showFlat(r.flat)
	}
	r.flatCanvas.Fill(playArea, 0)
	r.redraw(redrawAll)
	return nil
}

func (r *Runtime) buttons(flat int) ([]assets.SceneHandler, error) {
	if r.stage == nil || flat < 0 || flat >= len(r.stage.Scenes) {
		return nil, nil
	}
	return r.stage.SceneHandlers(flat)
}

func (r *Runtime) castNamed(name string) (assets.Cast, int) {
	for index, cast := range r.casts {
		if strings.EqualFold(cast.ScriptName, name) {
			return cast, index
		}
	}
	return assets.Cast{}, -1
}

func (r *Runtime) openCast(name string) (uint16, error) {
	file, status, err := r.find(name)
	if err != nil || status != 0 {
		return status, err
	}
	cast, err := r.workspace.OpenCast(file)
	if err != nil {
		return 0, err
	}
	r.casts = append(r.casts, cast)
	r.addActors(cast)
	if status := r.send(fmt.Sprintf("sendtocast(%q,opencast())", cast.ScriptName)); status != 0 {
		return status, nil
	}
	return r.tellActors(cast.Name, "openactor()"), nil
}

func (r *Runtime) addActors(cast assets.Cast) {
	for _, source := range cast.Actors {
		if _, status := r.actors.Lookup(source.Name); status == 0 {
			continue
		}
		poses := make([]string, len(source.Poses))
		for index, pose := range source.Poses {
			poses[index] = pose.Name
		}
		actor := scripts.NewCastActorRecord(cast.ScriptName, source.Name, source.Selector, source.Location, source.Script, poses)
		if position, found := r.star(actor.Set, actor.Star); found {
			actor.Position = position
		}
		r.actors.Add(actor)
		r.actorSources[actor] = actorSource{cast: cast, record: source}
	}
}

func (r *Runtime) tellActors(file, message string) uint16 {
	for index := 1; index <= r.actors.Count(); index++ {
		if actor, _ := r.actors.At(index); r.actorSources[actor].cast.Name == file {
			if status := r.send(fmt.Sprintf("sendtoactor(%q,%s)", actor.Name, message)); status != 0 {
				return status
			}
		}
	}
	return 0
}

func (r *Runtime) closeCast(name string) (uint16, error) {
	cast, index := r.castNamed(name)
	if index < 0 {
		return scripts.StatusNameNotFound, nil
	}
	if status := r.send(fmt.Sprintf("sendtocast(%q,closecast())", cast.ScriptName)); status != 0 {
		return status, nil
	}
	if status := r.tellActors(cast.Name, "closeactor()"); status != 0 {
		return status, nil
	}
	if _, index = r.castNamed(cast.ScriptName); index < 0 {
		return 0, nil
	}
	for row := 1; row <= r.actors.Count(); {
		actor, _ := r.actors.At(row)
		if r.actorSources[actor].cast.Name != cast.Name {
			row++
			continue
		}
		r.loops.Stop(scripts.LoopKindActor, actor.Name)
		r.forget(actor)
		delete(r.actorSources, actor)
		r.actors.Remove(actor.Name)
	}
	last := len(r.casts) - 1
	r.casts[index] = r.casts[last]
	r.casts = r.casts[:last]
	return 0, nil
}

func (r *Runtime) shopNamed(name string) (openShop, int) {
	for index, shop := range r.shops {
		if strings.EqualFold(shop.name, name) {
			return shop, index
		}
	}
	return openShop{}, -1
}

func (r *Runtime) loadShop(file string) (openShop, error) {
	header, err := r.resource(file, 0)
	if err != nil {
		return openShop{}, err
	}
	if len(header) < 0x929 || len(header) < 0x929+int(header[0x928]) {
		return openShop{}, fmt.Errorf("%s has no shop header", file)
	}
	archive, err := r.workspace.OpenPropArchive(file)
	if err != nil {
		return openShop{}, err
	}
	return openShop{file: file, name: string(header[0x929 : 0x929+int(header[0x928])]), script: binary.LittleEndian.Uint32(header[0x924:]), archive: archive}, nil
}

func (r *Runtime) openShopFile(name string) (uint16, error) {
	file, status, err := r.find(name)
	if err != nil || status != 0 {
		return status, err
	}
	shop, err := r.loadShop(file)
	if err != nil {
		return 0, err
	}
	r.addShop(shop)
	for _, name := range shop.archive.ListNames() {
		if r.props.Known(name) {
			continue
		}
		definition, _ := shop.archive.Definition(name)
		prop := r.props.Get(name)
		*prop = scripts.PropRecord{Name: definition.Name, Owner: "None", Set: definition.Set, Star: definition.Star, View: definition.DefaultView, Speed: 4, Scale: 1000, Walker: -1}
		if position, found := r.star(prop.Set, prop.Star); found {
			prop.X, prop.Y, prop.Z = int32(position[0]), int32(position[1]), int32(position[2])
		}
		r.props.AddToTable(name)
		r.propSources[strings.ToLower(name)] = propSource{shop: shop.name, definition: definition}
	}
	if status := r.send(fmt.Sprintf("sendtoshop(%q,openshop())", shop.name)); status != 0 {
		return status, nil
	}
	return r.tellProps(shop.name, "openprop()"), nil
}

func (r *Runtime) addShop(shop openShop) {
	r.shops, r.host.Shops = append(r.shops, shop), append(r.host.Shops, shop.name)
}

func (r *Runtime) tellProps(shop, message string) uint16 {
	for index := 0; index < r.props.TableCount(); index++ {
		name, _ := r.props.TableName(index + 1)
		if strings.EqualFold(r.propSources[strings.ToLower(name)].shop, shop) {
			if status := r.send(fmt.Sprintf("sendtoprop(%q,%s)", name, message)); status != 0 {
				return status
			}
		}
	}
	return 0
}

func (r *Runtime) closeShop(name string) (uint16, error) {
	shop, index := r.shopNamed(name)
	if index < 0 {
		return scripts.StatusNameNotFound, nil
	}
	if status := r.send(fmt.Sprintf("sendtoshop(%q,closeshop())", shop.name)); status != 0 {
		return status, nil
	}
	if status := r.tellProps(shop.name, "closeprop()"); status != 0 {
		return status, nil
	}
	if _, index = r.shopNamed(shop.name); index < 0 {
		return 0, nil
	}
	for row := 1; row <= r.props.TableCount(); {
		name, _ := r.props.TableName(row)
		if !strings.EqualFold(r.propSources[strings.ToLower(name)].shop, shop.name) {
			row++
			continue
		}
		prop, _ := r.props.Lookup(name)
		r.loops.Stop(scripts.LoopKindProp, name)
		r.forget(prop)
		r.props.Delete(name)
		delete(r.propSources, strings.ToLower(name))
	}
	last := len(r.shops) - 1
	r.shops[index], r.host.Shops[index] = r.shops[last], r.host.Shops[last]
	r.shops, r.host.Shops = r.shops[:last], r.host.Shops[:last]
	return 0, shop.archive.Close()
}

func (r *Runtime) propInstance(source, name string) (uint16, bool) {
	if !r.props.Known(source) {
		return scripts.StatusNameNotFound, false
	}
	if r.props.Known(name) {
		return 0, false
	}
	r.propSources[strings.ToLower(name)] = r.propSources[strings.ToLower(source)]
	return 0, true
}
