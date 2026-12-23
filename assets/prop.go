package assets

import (
	"encoding/binary"
	"fmt"
	"sort"
	"strings"
)

const (
	propListCountOffset       = 0x938
	propListRowsOffset        = 0x93c
	propListRowSize           = 0x10
	propDefinitionName        = 0x2a
	propViewCountOffset       = 0x5a
	propViewRowsOffset        = 0x5e
	propViewRowSize           = 0x20
	propViewNameOffset        = 0x10
	propDescriptorRows        = 0x76
	propDescriptorRowSize     = 0x2c
	propDescriptorFrameCount  = 0x70
	propDescriptorDegreeCount = 0x72
	propDescriptorSequences   = 0x2e
)

// ErrPropFrameNoVariant reports that no variant of a view matches a frame's
// sequence value. FUN_00421B70 returns false in that case, so the native projection
// draws nothing for the frame, so projectWorldProp treats this error as "not drawn".
var ErrPropFrameNoVariant = fmt.Errorf("prop frame has no variant for its sequence")
// propNoFrameResource marks a frame that no variant row serves at a degree's
// angle; FUN_00421B70 returns false for such a frame.
const propNoFrameResource = ^uint32(0)

type PropArchive struct {
	cache         *ResourceCache
	resourceCount uint32
	definitions   map[string]PropDefinition
	order         []string
}

type PropDefinition struct {
	Resource       uint32
	ScriptResource uint32
	Name           string
	views          map[string]uint32
	viewNames      []string
	// viewResources is each view's descriptor key in table order, the blocks the
	// warm-up walk (FUN_00421DD0) acquires for this definition.
	viewResources []uint32
	// DefaultView is the Pascal string at definition +0x6E. FUN_00420370 copies it into the
	// record's view (+0x7E), so a new record starts with this view.
	DefaultView string
	// Set and Star are where a new record of this prop stands.
	Set, Star string
}

type PropView struct {
	Resource  uint32
	Name      string
	Frames    [][]uint32
	variants  []PropFrameVariant
	sequences []int16
}

// PropFrameInfo is one selected variant row, named in the native order. The row
// is the 44-byte entry FUN_00421B70 copies, and FUN_00421820 reads it as follows
// (verified from the path A code, which is the only reader in the cache):
//
//	word 9  = Top     (low word axis, the y start)  rect[0]
//	word 10 = Left    (high word axis, the x start) rect[1]
//	word 11 = Bottom  (low word axis, the y end)    rect[2]
//	word 12 = Right   (high word axis, the x end)   rect[3]
//	word 13 = OriginY (the origin's low word)
//	word 14 = OriginX (the origin's high word)
//
// The packed point is low = y and high = x (see scripts.Point), so the extents are
// Bottom-Top along y, which is the frame's column count, and Right-Left along x,
// which is the frame's row count.
type PropFrameInfo struct {
	Resource                 uint32
	Angle                    int16
	Metric                   uint16
	Top, Left, Bottom, Right int16
	OriginY, OriginX         int16
}

// PropFrameVariant is one variant row of a view descriptor, named as PropFrameInfo.
type PropFrameVariant struct {
	Resource                 uint32
	Sequence                 int16
	Angle                    int16
	Metric                   uint16
	Top, Left, Bottom, Right int16
	OriginY, OriginX         int16
}

// propVariantRect reads the frame extents and origin of a 44-byte variant row in
// the native order described at PropFrameInfo.
func propVariantRect(row []byte) (top, left, bottom, right, originY, originX int16) {
	return int16(binary.LittleEndian.Uint16(row[0x12:0x14])), int16(binary.LittleEndian.Uint16(row[0x14:0x16])),
		int16(binary.LittleEndian.Uint16(row[0x16:0x18])), int16(binary.LittleEndian.Uint16(row[0x18:0x1a])),
		int16(binary.LittleEndian.Uint16(row[0x1a:0x1c])), int16(binary.LittleEndian.Uint16(row[0x1c:0x1e]))
}

func (w Workspace) OpenPropArchive(name string) (*PropArchive, error) {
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
	list, err := readPropResource(cache, 0)
	if err != nil {
		return nil, err
	}
	if len(list) < propListRowsOffset {
		return nil, fmt.Errorf("prop list resource is truncated")
	}
	countValue := binary.LittleEndian.Uint32(list[propListCountOffset : propListCountOffset+4])
	if uint64(countValue) > uint64((len(list)-propListRowsOffset)/propListRowSize) {
		return nil, fmt.Errorf("prop list count %d exceeds resource size %d", countValue, len(list))
	}
	count := int(countValue)
	archive := &PropArchive{cache: cache, resourceCount: header.CountB, definitions: make(map[string]PropDefinition, count)}
	for index := range count {
		row := list[propListRowsOffset+index*propListRowSize : propListRowsOffset+(index+1)*propListRowSize]
		resource := binary.LittleEndian.Uint32(row[:4])
		if resource >= header.CountB {
			return nil, fmt.Errorf("prop list row %d references resource %d outside %d entries", index, resource, header.CountB)
		}
		data, err := readPropResource(cache, resource)
		if err != nil {
			return nil, fmt.Errorf("read prop definition %d: %w", resource, err)
		}
		definition, err := parsePropDefinition(resource, data, header.CountB)
		if err != nil {
			return nil, fmt.Errorf("parse prop definition %d: %w", resource, err)
		}
		key := asciiUpper(definition.Name)
		if _, exists := archive.definitions[key]; exists {
			return nil, fmt.Errorf("prop list contains duplicate definition %q", definition.Name)
		}
		archive.definitions[key] = definition
		archive.order = append(archive.order, definition.Name)
	}
	failed = false
	return archive, nil
}

// definitionField reads one Pascal name of a prop definition, empty when the record is short.
func definitionField(data []byte, offset int) string {
	if len(data) <= offset {
		return ""
	}
	exact, err := pascalField(data[offset:])
	if err != nil {
		return ""
	}
	return strings.TrimSpace(exact)
}

func parsePropDefinition(resource uint32, data []byte, resourceCount uint32) (PropDefinition, error) {
	if len(data) <= propDefinitionName {
		return PropDefinition{}, fmt.Errorf("definition resource is shorter than its name field")
	}
	name, err := propName(data[propDefinitionName:])
	if err != nil {
		return PropDefinition{}, err
	}
	if len(data) < propViewRowsOffset {
		return PropDefinition{}, fmt.Errorf("definition %q view table header is truncated", name)
	}
	countValue := binary.LittleEndian.Uint32(data[propViewCountOffset : propViewCountOffset+4])
	if uint64(countValue) > uint64((len(data)-propViewRowsOffset)/propViewRowSize) {
		return PropDefinition{}, fmt.Errorf("definition %q view count %d exceeds resource size %d", name, countValue, len(data))
	}
	count := int(countValue)
	definition := PropDefinition{Resource: resource, ScriptResource: binary.LittleEndian.Uint32(data[0x26:0x2a]), Set: definitionField(data, 0x3a), Star: definitionField(data, 0x4a), DefaultView: definitionField(data, 0x6e), Name: name, views: make(map[string]uint32, count)}
	for index := range count {
		row := data[propViewRowsOffset+index*propViewRowSize : propViewRowsOffset+(index+1)*propViewRowSize]
		descriptor := binary.LittleEndian.Uint32(row[:4])
		if descriptor >= resourceCount {
			return PropDefinition{}, fmt.Errorf("view %d references descriptor %d outside %d entries", index, descriptor, resourceCount)
		}
		exactName, err := pascalField(row[propViewNameOffset:])
		if err != nil {
			return PropDefinition{}, fmt.Errorf("view %d name: %w", index, err)
		}
		viewName := strings.TrimSpace(exactName)
		key := asciiUpper(viewName)
		if _, exists := definition.views[key]; exists {
			return PropDefinition{}, fmt.Errorf("definition %q has duplicate view %q", name, viewName)
		}
		definition.views[key] = descriptor
		definition.viewNames = append(definition.viewNames, exactName)
		definition.viewResources = append(definition.viewResources, descriptor)
	}
	return definition, nil
}

// WarmRecord is the record propwarm and shopwarm walk for a prop: its definition's
// view descriptors in table order, read through this archive's cache. found is false
// when the archive has no definition with that name.
func (a *PropArchive) WarmRecord(name string) (WarmRecord, bool) {
	if a == nil || a.cache == nil {
		return WarmRecord{}, false
	}
	definition, found := a.definitions[asciiUpper(name)]
	if !found {
		return WarmRecord{}, false
	}
	return WarmRecord{Cache: a.cache, Blocks: append([]uint32(nil), definition.viewResources...)}, true
}

func (a *PropArchive) Definition(name string) (PropDefinition, bool) {
	definition, found := a.definitions[asciiUpper(name)]
	return definition, found
}

// HasView reports whether a view name is in this definition's view list. That is
// the test FUN_00421D00 makes for propview: it compares each row's whole Pascal
// name with the argument, lengths first, and folds only A to Z (FUN_0042E5B0
// through the table at 0x0045DDF0). Names are not trimmed here, unlike the views
// map that View uses.
func (d PropDefinition) ViewResource(view string) (uint32, bool) {
	for name, resource := range d.views {
		if strings.EqualFold(name, view) {
			return resource, true
		}
	}
	return 0, false
}

func (d PropDefinition) HasView(view string) bool {
	folded := asciiUpper(view)
	for _, name := range d.viewNames {
		if asciiUpper(name) == folded {
			return true
		}
	}
	return false
}

// ViewListed reports whether a view is in the view list of the definition that
// the named prop reads. known is false when the archive has no definition with
// that name, so the caller can tell a missing list from a missing view.
func (a *PropArchive) ViewListed(prop, view string) (listed, known bool) {
	if a == nil {
		return false, false
	}
	definition, found := a.Definition(prop)
	if !found {
		return false, false
	}
	return definition.HasView(view), true
}

func (a *PropArchive) View(propName, viewName string) (PropView, error) {
	if a == nil || a.cache == nil {
		return PropView{}, fmt.Errorf("prop archive is closed")
	}
	definition, found := a.definitions[asciiUpper(propName)]
	if !found {
		return PropView{}, fmt.Errorf("prop definition %q is absent", propName)
	}
	resource, found := definition.views[asciiUpper(viewName)]
	if !found {
		return PropView{}, fmt.Errorf("prop view %q is absent from %q", viewName, definition.Name)
	}
	data, err := readPropResource(a.cache, resource)
	if err != nil {
		return PropView{}, fmt.Errorf("read prop view descriptor %d: %w", resource, err)
	}
	return ParseView(resource, viewName, data, a.resourceCount)
}

// ParseView decodes a view descriptor: its frame sequence and its rows of angled pictures.
func ParseView(resource uint32, viewName string, data []byte, resourceCount uint32) (PropView, error) {
	if len(data) < propDescriptorRows {
		return PropView{}, fmt.Errorf("prop view descriptor %d is truncated", resource)
	}
	frameCount := int(binary.LittleEndian.Uint16(data[propDescriptorFrameCount : propDescriptorFrameCount+2]))
	degreeCountValue := binary.LittleEndian.Uint32(data[propDescriptorDegreeCount : propDescriptorDegreeCount+4])
	if frameCount == 0 || degreeCountValue == 0 || uint64(degreeCountValue) > uint64((len(data)-propDescriptorRows)/propDescriptorRowSize) {
		return PropView{}, fmt.Errorf("prop view descriptor %d has invalid frames=%d degrees=%d size=%d", resource, frameCount, degreeCountValue, len(data))
	}
	degreeCount := int(degreeCountValue)
	if uint64(propDescriptorSequences)+uint64(frameCount)*2 > uint64(len(data)) {
		return PropView{}, fmt.Errorf("prop view descriptor %d sequence table for %d frames is truncated", resource, frameCount)
	}
	variants := make([]PropFrameVariant, degreeCount)
	for degree := range variants {
		row := data[propDescriptorRows+degree*propDescriptorRowSize : propDescriptorRows+(degree+1)*propDescriptorRowSize]
		variantResource := binary.LittleEndian.Uint32(row[:4])
		if variantResource >= resourceCount {
			return PropView{}, fmt.Errorf("prop view descriptor %d variant %d references resource %d outside %d entries", resource, degree, variantResource, resourceCount)
		}
		top, left, bottom, right, originY, originX := propVariantRect(row)
		variants[degree] = PropFrameVariant{Resource: variantResource, Sequence: int16(binary.LittleEndian.Uint16(row[8:10])), Angle: int16(binary.LittleEndian.Uint16(row[0x28:0x2a])), Metric: binary.LittleEndian.Uint16(row[0x2a:0x2c]), Top: top, Left: left, Bottom: bottom, Right: right, OriginY: originY, OriginX: originX}
	}
	sequences := make([]int16, frameCount)
	for frame := range sequences {
		sequences[frame] = int16(binary.LittleEndian.Uint16(data[propDescriptorSequences+frame*2 : propDescriptorSequences+frame*2+2]))
	}
	// Each frame resolves as FUN_00421B70 resolves it: the frame's sequence
	// (stored one-based) picks the variant nearest the degree row's angle.
	frames := make([][]uint32, degreeCount)
	for degree := range frames {
		frames[degree] = make([]uint32, frameCount)
		for frame := range frames[degree] {
			frames[degree][frame] = propNoFrameResource
			if variant, selected := selectPropVariant(variants, sequences[frame]-1, variants[degree].Angle); selected {
				frames[degree][frame] = variant.Resource
			}
		}
	}
	return PropView{Resource: resource, Name: viewName, Frames: frames, variants: variants, sequences: sequences}, nil
}

func (a *PropArchive) FrameInfo(propName, viewName string, frameIndex int, angle int16) (PropFrameInfo, error) {
	if a == nil || a.cache == nil {
		return PropFrameInfo{}, fmt.Errorf("prop archive is closed")
	}
	definition, found := a.definitions[asciiUpper(propName)]
	if !found {
		return PropFrameInfo{}, fmt.Errorf("prop definition %q is absent", propName)
	}
	resource, found := definition.views[asciiUpper(viewName)]
	if !found {
		return PropFrameInfo{}, fmt.Errorf("prop view %q is absent from %q", viewName, definition.Name)
	}
	data, err := readPropResource(a.cache, resource)
	if err != nil {
		return PropFrameInfo{}, fmt.Errorf("read prop view descriptor %d: %w", resource, err)
	}
	if len(data) < propDescriptorRows {
		return PropFrameInfo{}, fmt.Errorf("prop view descriptor %d is truncated", resource)
	}
	frameCount := int(binary.LittleEndian.Uint16(data[propDescriptorFrameCount : propDescriptorFrameCount+2]))
	variantCountValue := binary.LittleEndian.Uint32(data[propDescriptorDegreeCount : propDescriptorDegreeCount+4])
	if frameIndex < 0 || frameCount == 0 || uint64(propDescriptorRows)+uint64(variantCountValue)*propDescriptorRowSize > uint64(len(data)) || uint64(propDescriptorSequences)+uint64(frameCount)*2 > uint64(len(data)) {
		return PropFrameInfo{}, fmt.Errorf("prop view descriptor %d has invalid frame/variant tables", resource)
	}
	sequence := int16(binary.LittleEndian.Uint16(data[0x2e+(frameIndex%frameCount)*2:0x30+(frameIndex%frameCount)*2])) - 1
	closest, selected := int16(1000), false
	var result PropFrameInfo
	for index := 0; index < int(variantCountValue); index++ {
		row := data[propDescriptorRows+index*propDescriptorRowSize : propDescriptorRows+(index+1)*propDescriptorRowSize]
		if int16(binary.LittleEndian.Uint16(row[8:10])) != sequence {
			continue
		}
		distance := nativeAngleDistance(int16(binary.LittleEndian.Uint16(row[0x28:0x2a])), angle)
		if distance < closest {
			closest, selected = distance, true
			top, left, bottom, right, originY, originX := propVariantRect(row)
			result = PropFrameInfo{Resource: binary.LittleEndian.Uint32(row[:4]), Angle: int16(binary.LittleEndian.Uint16(row[0x28:0x2a])), Metric: binary.LittleEndian.Uint16(row[0x2a:0x2c]), Top: top, Left: left, Bottom: bottom, Right: right, OriginY: originY, OriginX: originX}
			if distance < 1 {
				break
			}
		}
	}
	if !selected {
		return PropFrameInfo{}, fmt.Errorf("%w: prop view %q frame %d sequence %d at angle %d", ErrPropFrameNoVariant, viewName, frameIndex, sequence, angle)
	}
	return result, nil
}

func (v PropView) FrameInfo(frameIndex int, angle int16) (PropFrameInfo, error) {
	if frameIndex < 0 || len(v.sequences) == 0 {
		return PropFrameInfo{}, fmt.Errorf("prop view %q frame index %d is invalid", v.Name, frameIndex)
	}
	sequence := v.sequences[frameIndex%len(v.sequences)] - 1
	variant, selected := selectPropVariant(v.variants, sequence, angle)
	if !selected {
		return PropFrameInfo{}, fmt.Errorf("%w: prop view %q frame %d sequence %d at angle %d", ErrPropFrameNoVariant, v.Name, frameIndex, sequence, angle)
	}
	return PropFrameInfo{Resource: variant.Resource, Angle: variant.Angle, Metric: variant.Metric, Top: variant.Top, Left: variant.Left, Bottom: variant.Bottom, Right: variant.Right, OriginY: variant.OriginY, OriginX: variant.OriginX}, nil
}

// selectPropVariant is the variant scan of FUN_00421B70: the first variant whose
// sequence matches and whose angle is nearest, stopping at an exact match.
func selectPropVariant(variants []PropFrameVariant, sequence, angle int16) (PropFrameVariant, bool) {
	closest, selected := int16(1000), false
	var result PropFrameVariant
	for _, variant := range variants {
		if variant.Sequence != sequence {
			continue
		}
		distance := nativeAngleDistance(variant.Angle, angle)
		if distance < closest {
			closest, selected = distance, true
			result = variant
			if distance < 1 {
				break
			}
		}
	}
	return result, selected
}

// FrameCount is the number of entries in the view's sequence, which is the count
// the native frame cursor wraps at.
func (v PropView) FrameCount() int { return len(v.sequences) }

// NextFrameCursor steps a prop record's sequence cursor the way FUN_00421B70 does
// at 0x00421C02..0x00421C2D: the cursor selects the frame it is at, then is stored
// back as cursor+1, and is reset to 0 once that value reaches the view's sequence
// count (the signed word at resource +0x70). So the cursor cycles through
// 0..count-1, and a count of zero or less keeps it at 0.
func NextFrameCursor(cursor int16, frameCount int) int16 {
	next := int(cursor) + 1
	if next >= frameCount {
		return 0
	}
	return int16(next)
}

func (v PropView) FrameResource(degree, frame int) (uint32, error) {
	if degree < 0 || degree >= len(v.Frames) || frame < 0 || frame >= len(v.Frames[degree]) {
		return 0, fmt.Errorf("prop view %q frame %d/%d is outside %d degree rows", v.Name, degree, frame, len(v.Frames))
	}
	if v.Frames[degree][frame] == propNoFrameResource {
		return 0, fmt.Errorf("prop view %q frame %d has no variant at degree row %d", v.Name, frame, degree)
	}
	return v.Frames[degree][frame], nil
}

func (a *PropArchive) Resource(index uint32) ([]byte, error) {
	if a == nil || a.cache == nil {
		return nil, fmt.Errorf("prop archive is closed")
	}
	if index >= a.resourceCount {
		return nil, fmt.Errorf("prop resource %d is outside %d entries", index, a.resourceCount)
	}
	return readPropResource(a.cache, index)
}

func (a *PropArchive) Close() error {
	if a == nil || a.cache == nil {
		return nil
	}
	cache := a.cache
	a.cache = nil
	a.definitions = nil
	return cache.Close()
}

func readPropResource(cache *ResourceCache, index uint32) ([]byte, error) {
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

func propName(field []byte) (string, error) {
	exact, err := pascalField(field)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(exact), nil
}

// pascalField returns a Pascal string's characters from a fixed field, without
// trimming. The view list compares names this way, so a trailing space counts.
func pascalField(field []byte) (string, error) {
	if len(field) == 0 || int(field[0])+1 > len(field) {
		return "", fmt.Errorf("Pascal prop name length exceeds its %d-byte field", len(field))
	}
	return string(field[1 : 1+int(field[0])]), nil
}

// ListNames lists the definition names in the order the shop's list rows give
// them, which is the order its props enter the game's prop table.
func (a *PropArchive) ListNames() []string {
	if a == nil {
		return nil
	}
	return append([]string(nil), a.order...)
}

// Names lists the definition names in upper case, sorted.
func (a *PropArchive) Names() []string {
	if a == nil {
		return nil
	}
	names := make([]string, 0, len(a.definitions))
	for _, definition := range a.definitions {
		names = append(names, definition.Name)
	}
	sort.Strings(names)
	return names
}
