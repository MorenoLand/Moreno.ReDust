package assets

import (
	"encoding/binary"
	"fmt"
	"strings"
)

const setViewTableOffset = 0x1c10
const setViewRowSize = 0x20
const setBackgroundRowSize = 0x1c
const setPaletteOffset = 0x1270
const setPaletteSize = 0x800

const (
	SetDirectionNorth int16 = 1
	SetDirectionSouth int16 = 2
	SetDirectionEast  int16 = 3
	SetDirectionWest  int16 = 4
)

type SetView struct {
	SceneID        uint16
	DirectionID    uint16
	Flags          uint16
	ReferenceIndex uint16
	Name           []byte
	Resource       uint32
	// Scripted is non-zero when the scene has its own script in Resource.
	Scripted uint16
}

// IsCell reports whether the view is a walkable cell of the set's graph.
//
// SetView.Flags bit 0 is set on every view that has no entry in the set's background
// table. Across the five sets measured, the correspondence is exact in both directions:
// NITE.SET has 225 views of which 52 carry Flags == 0 and the table spans exactly those
// same 52 (DirectionID, SceneID) pairs; BANK.SET 3 of 12 and 3; COURT.SET 8 of 20 and 8;
// UNDER/HUB.SET 16 of 49 and 16; STORE.SET 2 of 12 and 2. So bit 0 clear means "this view
// is a real cell" and set means "this view is a backdrop with no edges".
//
// Only Flags values 0 and 1 occur, so the test is written against the bit; the observed
// data cannot distinguish it from Flags == 0 and the bit form is the one that survives a
// future flag being added.
func (v SetView) IsCell() bool {
	return v.Flags&1 == 0
}

// ViewBlocked reports whether the view at DirectionID x and SceneID y has Flags
// set, which stops a ball (FUN_00406B70). A missing view is not blocked.
func (s *Set) ViewBlocked(x, y int) bool {
	if s == nil {
		return false
	}
	for _, view := range s.views {
		if int(view.DirectionID) == x && int(view.SceneID) == y {
			return view.Flags != 0
		}
	}
	return false
}

// CellViews returns the set's walkable cells in table order.
func (s *Set) CellViews() []SetView {
	if s == nil {
		return nil
	}
	cells := make([]SetView, 0, len(s.views))
	for _, view := range s.views {
		if view.IsCell() {
			cells = append(cells, view)
		}
	}
	return cells
}

type Set struct {
	closeUp bool
	cache              *ResourceCache
	views              []SetView
	walkable           map[[2]int]bool
	backgroundResource uint32
	backgroundCount    int
	backgroundTable    []byte
	palette            []byte
	secondaryResource  uint32
	resourceCount      uint32
	cameraPullback     int
	cameraHeight       int
	file               string
	scriptResource     uint32
	sceneScripts       []uint32

	// pointerTop, pointerLeft, pointerWidth and pointerHeight are the metadata
	// words (+0x16, +0x14, +0x2A, +0x2C) FUN_004195F0 copies into DAT_00459A56,
	// DAT_00459A54, DAT_00459A50 and DAT_00459A52. FUN_004057D0 builds the set's
	// pointer rectangle from them: Top = +0x16, Left = +0x14, Right = Left + width
	// (+0x2A) and Bottom = Top + height (+0x2C).
	pointerTop    int16
	pointerLeft   int16
	pointerWidth  int16
	pointerHeight int16
	// setWidth and setHeight are the metadata words setwidth and setheight read
	// (offsets 0x26 and 0x28, FUN_0041B450 and FUN_0041B4A0).
	setWidth, setHeight int16
	// name is the Pascal string at metadata offset 0x1B7C, the set's name. FUN_004195F0
	// copies it with FUN_0042E6C0 into DAT_00459A82, the word the path B pointinprop
	// gate compares each projected prop's owner against.
	name string
}

// setNameOffset is the metadata offset of the set's Pascal name (FUN_004195F0 reads
// it from resource 0 at +0x1B7C).
const setNameOffset = 0x1b7c

// pascalAt reads the length-prefixed string at offset, clipped to the data. A missing
// offset gives the empty string, which is the native's zero-length value.
func pascalAt(data []byte, offset int) string {
	if offset >= len(data) {
		return ""
	}
	length := int(data[offset])
	if offset+1+length > len(data) {
		length = len(data) - offset - 1
	}
	return string(data[offset+1 : offset+1+length])
}

// File is the name the set was opened under.
func (s *Set) File() string { return s.file }

// Name is the open set's name, DAT_00459A82 (the Pascal string at metadata +0x1B7C).
func (s *Set) Name() string { return s.name }

// ScriptResource is the set script's resource (u32 at metadata offset 0x1B78,
// read by FUN_004195F0 into DAT_00459A48).
func (s *Set) ScriptResource() uint32 { return s.scriptResource }

// SceneScriptResource is the script resource of the scene with the given id,
// from the table at metadata offset 0x1B8C that FUN_0041A1A0 indexes.
func (s *Set) SceneScriptResource(sceneID uint16) (uint32, bool) {
	if int(sceneID) >= len(s.sceneScripts) {
		return 0, false
	}
	return s.sceneScripts[sceneID], true
}

// CameraPullback and CameraHeight are the set's camera fields, loaded by
// FUN_004195F0 from the metadata resource (offsets 0x18 and 0x1A) into the
// globals DAT_00459A4C and DAT_00459A4E that FUN_00406570 builds the camera
// from.
func (s *Set) CameraPullback() int { return s.cameraPullback }
func (s *Set) CameraHeight() int   { return s.cameraHeight }

// PointerExtent returns the four inputs of the set's pointer rectangle, verified
// from FUN_004195F0: top (+0x16), left (+0x14), width (+0x2A) and height (+0x2C).
// The rectangle itself is derived by the scripts package, which owns the native
// rectangle rules.
func (s *Set) PointerExtent() (top, left, width, height int16) {
	return s.pointerTop, s.pointerLeft, s.pointerWidth, s.pointerHeight
}

// SetSize returns the two metadata words setwidth and setheight read: FUN_0041B450
// reads the word at offset 0x26 and FUN_0041B4A0 the word at 0x28.
func (s *Set) SetSize() (width, height int16) { return s.setWidth, s.setHeight }

func (w Workspace) OpenSet(name string) (*Set, error) {
	cache, err := w.OpenResourceCache(name)
	if err != nil {
		return nil, err
	}
	failed := true
	defer func() {
		if failed {
			_ = cache.Close()
		}
	}()
	header, err := cache.Header()
	if err != nil {
		return nil, err
	}
	metadata, err := readSetResource(cache, 0)
	if err != nil {
		return nil, fmt.Errorf("read SET metadata: %w", err)
	}
	if len(metadata) < setPaletteOffset+setPaletteSize || len(metadata) < setViewTableOffset {
		return nil, fmt.Errorf("SET metadata is shorter than its view and palette tables")
	}
	viewCount := binary.LittleEndian.Uint32(metadata[0x1c0c:0x1c10])
	if uint64(viewCount) > uint64((len(metadata)-setViewTableOffset)/setViewRowSize) {
		return nil, fmt.Errorf("SET view count %d exceeds its metadata table", viewCount)
	}
	backgroundCount := int(binary.LittleEndian.Uint32(metadata[8:12]))
	backgroundResource := binary.LittleEndian.Uint32(metadata[0x1e:0x22])
	secondaryResource := binary.LittleEndian.Uint32(metadata[0x22:0x26])
	if backgroundResource >= header.CountB || secondaryResource >= header.CountB {
		return nil, fmt.Errorf("SET table resources %d/%d exceed %d entries", backgroundResource, secondaryResource, header.CountB)
	}
	backgroundTable, err := readSetResource(cache, backgroundResource)
	if err != nil {
		return nil, fmt.Errorf("read SET background table resource %d: %w", backgroundResource, err)
	}
	if backgroundCount < 0 || uint64(backgroundCount)*setBackgroundRowSize > uint64(len(backgroundTable)) {
		return nil, fmt.Errorf("SET background row count %d exceeds resource %d (%d bytes)", backgroundCount, backgroundResource, len(backgroundTable))
	}
	views := make([]SetView, int(viewCount))
	for index := range views {
		offset := setViewTableOffset + index*setViewRowSize
		row := metadata[offset : offset+setViewRowSize]
		viewName, err := stagePascalString(row, 12, len(row))
		if err != nil {
			return nil, fmt.Errorf("SET view %d name: %w", index, err)
		}
		resource := binary.LittleEndian.Uint32(row[28:32])
		if resource >= header.CountB {
			return nil, fmt.Errorf("SET view %d references resource %d outside %d entries", index, resource, header.CountB)
		}
		views[index] = SetView{Scripted: binary.LittleEndian.Uint16(row[4:6]), SceneID: binary.LittleEndian.Uint16(row[0:2]), DirectionID: binary.LittleEndian.Uint16(row[2:4]), Flags: binary.LittleEndian.Uint16(row[8:10]), ReferenceIndex: binary.LittleEndian.Uint16(row[10:12]), Name: viewName, Resource: resource}
	}
	var sceneScripts []uint32
	for offset := 0x1b8c; offset+4 <= 0x1c0c && offset+4 <= len(metadata); offset += 4 {
		sceneScripts = append(sceneScripts, binary.LittleEndian.Uint32(metadata[offset:offset+4]))
	}
	failed = false
	return &Set{closeUp: binary.LittleEndian.Uint16(metadata[0x3a:0x3c]) != 0, cache: cache, views: views, backgroundResource: backgroundResource, backgroundCount: backgroundCount, backgroundTable: backgroundTable, palette: append([]byte(nil), metadata[setPaletteOffset:setPaletteOffset+setPaletteSize]...), secondaryResource: secondaryResource, setWidth: int16(binary.LittleEndian.Uint16(metadata[0x26:0x28])), setHeight: int16(binary.LittleEndian.Uint16(metadata[0x28:0x2a])), resourceCount: header.CountB, cameraPullback: int(binary.LittleEndian.Uint16(metadata[0x18:0x1a])), cameraHeight: int(binary.LittleEndian.Uint16(metadata[0x1a:0x1c])), pointerTop: int16(binary.LittleEndian.Uint16(metadata[0x16:0x18])), pointerLeft: int16(binary.LittleEndian.Uint16(metadata[0x14:0x16])), pointerWidth: int16(binary.LittleEndian.Uint16(metadata[0x2a:0x2c])), pointerHeight: int16(binary.LittleEndian.Uint16(metadata[0x2c:0x2e])), file: name, name: pascalAt(metadata, setNameOffset), scriptResource: binary.LittleEndian.Uint32(metadata[0x1b78:0x1b7c]), sceneScripts: sceneScripts}, nil
}

func readSetResource(cache *ResourceCache, index uint32) ([]byte, error) {
	lease, err := cache.Acquire(index)
	if err != nil {
		return nil, err
	}
	data, readErr := lease.Bytes()
	closeErr := lease.Close()
	if readErr != nil {
		return nil, readErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	return data, nil
}

func (s *Set) Views() []SetView {
	if s == nil {
		return nil
	}
	views := make([]SetView, len(s.views))
	for index, view := range s.views {
		view.Name = append([]byte(nil), view.Name...)
		views[index] = view
	}
	return views
}

func (s *Set) FindView(name string) (SetView, bool) {
	if s == nil {
		return SetView{}, false
	}
	for _, view := range s.views {
		if len(view.Name) > 0 && strings.EqualFold(string(view.Name[1:]), name) {
			view.Name = append([]byte(nil), view.Name...)
			return view, true
		}
	}
	return SetView{}, false
}

func (s *Set) FindViewByIDs(directionID, sceneID uint16) (SetView, bool) {
	if s == nil {
		return SetView{}, false
	}
	for _, view := range s.views {
		if view.DirectionID == directionID && view.SceneID == sceneID {
			view.Name = append([]byte(nil), view.Name...)
			return view, true
		}
	}
	return SetView{}, false
}

// BackgroundRow is one row of the set's background table: the point it leaves, the point
// it enters, and the background resource drawn for that move. Development tools list the
// rows to choose a start point; the game reads them through BackgroundResourceForPoints.
type BackgroundRow struct {
	From, To [3]int16
	Resource uint32
}

// BackgroundRows lists every row of the background table in table order.
func (s *Set) BackgroundRows() []BackgroundRow {
	if s == nil {
		return nil
	}
	rows := make([]BackgroundRow, 0, s.backgroundCount)
	for index := 0; index < s.backgroundCount; index++ {
		row := s.backgroundTable[index*setBackgroundRowSize : (index+1)*setBackgroundRowSize]
		var entry BackgroundRow
		for axis := 0; axis < 3; axis++ {
			entry.From[axis] = int16(binary.LittleEndian.Uint16(row[axis*2 : axis*2+2]))
			entry.To[axis] = int16(binary.LittleEndian.Uint16(row[(axis+3)*2 : (axis+4)*2]))
		}
		entry.Resource = binary.LittleEndian.Uint32(row[24:28])
		rows = append(rows, entry)
	}
	return rows
}

func (s *Set) BackgroundResourceForPoints(from, to [3]int16) (uint32, bool, error) {
	if s == nil {
		return 0, false, fmt.Errorf("SET is unavailable")
	}
	for index := 0; index < s.backgroundCount; index++ {
		offset := index * setBackgroundRowSize
		row := s.backgroundTable[offset : offset+setBackgroundRowSize]
		matches := true
		for axis, point := range from {
			if int16(binary.LittleEndian.Uint16(row[axis*2:axis*2+2])) != point {
				matches = false
				break
			}
		}
		if !matches {
			continue
		}
		for axis, point := range to {
			if int16(binary.LittleEndian.Uint16(row[(axis+3)*2:(axis+4)*2])) != point {
				matches = false
				break
			}
		}
		if !matches {
			continue
		}
		resource := binary.LittleEndian.Uint32(row[24:28])
		if resource >= s.resourceCount {
			return 0, false, fmt.Errorf("SET background row %d references resource %d outside %d entries", index, resource, s.resourceCount)
		}
		return resource, true, nil
	}
	return 0, false, nil
}

func (s *Set) BackgroundResourceForDirection(view SetView, direction int16) (uint32, bool, error) {
	if direction < SetDirectionNorth || direction > SetDirectionWest {
		return 0, false, fmt.Errorf("SET direction %d is invalid", direction)
	}
	from := [3]int16{int16(view.DirectionID), int16(view.SceneID), direction}
	to := from
	switch direction {
	case SetDirectionNorth:
		to[1]--
	case SetDirectionSouth:
		to[1]++
	case SetDirectionEast:
		to[0]++
	case SetDirectionWest:
		to[0]--
	}
	resource, found, err := s.BackgroundResourceForPoints(from, to)
	if err != nil || found {
		return resource, found, err
	}
	rotated := int16(0)
	switch direction {
	case SetDirectionNorth:
		rotated = SetDirectionEast
	case SetDirectionSouth:
		rotated = SetDirectionWest
	case SetDirectionEast:
		rotated = SetDirectionSouth
	case SetDirectionWest:
		rotated = SetDirectionNorth
	}
	to = from
	to[2] = rotated
	return s.BackgroundResourceForPoints(from, to)
}

func (s *Set) BackgroundTableResource() uint32 {
	if s == nil {
		return 0
	}
	return s.backgroundResource
}

func (s *Set) Palette() []byte {
	if s == nil {
		return nil
	}
	return append([]byte(nil), s.palette...)
}

func (s *Set) SecondaryResource() uint32 {
	if s == nil {
		return 0
	}
	return s.secondaryResource
}

func (s *Set) Resource(index uint32) ([]byte, error) {
	if s == nil || s.cache == nil {
		return nil, fmt.Errorf("SET is closed")
	}
	return readSetResource(s.cache, index)
}

func (s *Set) Close() error {
	if s == nil || s.cache == nil {
		return nil
	}
	cache := s.cache
	s.cache = nil
	return cache.Close()
}

// Walkable reports whether the set has a walkable cell at cell coordinates x
// and y: DirectionID is the x cell and SceneID the y cell, the grid a world
// position divided by 256 lands in.
func (s *Set) Walkable(x, y int) bool {
	if s == nil {
		return false
	}
	if s.walkable == nil {
		s.walkable = make(map[[2]int]bool, len(s.views))
		for _, view := range s.views {
			if view.IsCell() {
				s.walkable[[2]int{int(view.DirectionID), int(view.SceneID)}] = true
			}
		}
	}
	return s.walkable[[2]int{x, y}]
}

// CloseUp reports whether each background row ends with a finer picture of its first view.
func (s *Set) CloseUp() bool { return s != nil && s.closeUp }
