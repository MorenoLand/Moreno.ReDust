package render

import (
	"encoding/binary"
	"fmt"
	"image"
)

const spriteRowLimit = 0x200

// Sprite is one run-length encoded picture: its size, its anchor and its rows of runs.
type Sprite struct {
	Width, Height    int
	OriginX, OriginY int
	rows             [][]byte
}

// Surface is an 8-bit canvas without a palette, as the engine keeps its views.
type Surface struct {
	Width, Height int
	Pixels        []byte
}

func NewSurface(width, height int) *Surface {
	return &Surface{Width: width, Height: height, Pixels: make([]byte, width*height)}
}

func (s *Surface) Bounds() image.Rectangle { return image.Rect(0, 0, s.Width, s.Height) }

func (s *Surface) Fill(area image.Rectangle, value byte) {
	area = area.Intersect(s.Bounds())
	for y := area.Min.Y; y < area.Max.Y; y++ {
		row := s.Pixels[y*s.Width+area.Min.X : y*s.Width+area.Max.X]
		for x := range row {
			row[x] = value
		}
	}
}

// Copy copies an area of source to the point at, clipped to both canvases.
func (s *Surface) Copy(source *Surface, area image.Rectangle, at image.Point) {
	offset := at.Sub(area.Min)
	area = area.Intersect(source.Bounds()).Intersect(s.Bounds().Sub(offset))
	for y := area.Min.Y; y < area.Max.Y; y++ {
		to := (y+offset.Y)*s.Width + area.Min.X + offset.X
		copy(s.Pixels[to:to+area.Dx()], source.Pixels[y*source.Width+area.Min.X:y*source.Width+area.Max.X])
	}
}

func DecodeSprite(data []byte) (*Sprite, error) {
	if len(data) < 8 {
		return nil, fmt.Errorf("sprite header is truncated")
	}
	word := func(at int) int { return int(int16(binary.LittleEndian.Uint16(data[at:]))) }
	sprite := &Sprite{Height: word(0), Width: word(2), OriginY: word(4), OriginX: word(6)}
	if sprite.Width < 1 || sprite.Width > spriteRowLimit || sprite.Height < 1 {
		return nil, fmt.Errorf("sprite size %dx%d is invalid", sprite.Width, sprite.Height)
	}
	sprite.rows = make([][]byte, sprite.Height)
	position := 8
	for row := range sprite.rows {
		if position+2 > len(data) {
			return nil, fmt.Errorf("sprite row %d has no length", row)
		}
		length := int(binary.LittleEndian.Uint16(data[position:]))
		position += 2
		if length > len(data)-position {
			return nil, fmt.Errorf("sprite row %d needs %d bytes, %d remain", row, length, len(data)-position)
		}
		sprite.rows[row], position = data[position:position+length], position+length
	}
	return sprite, nil
}

// eachRun walks one encoded row. kind is 0 for a copy of the row above, 1 for a skip, 2 for a
// fill and 3 for literal pixels; pixels holds the fill colour or the literals.
func (s *Sprite) eachRun(row int, visit func(x, length int, kind byte, pixels []byte) bool) {
	encoded, x := s.rows[row], 0
	for position := 0; x < s.Width && position < len(encoded); {
		command := encoded[position]
		length, kind, size := int(command>>2), command&3, 0
		position++
		if kind == 2 {
			size = 1
		} else if kind == 3 {
			size = length
		}
		if position+size > len(encoded) {
			return
		}
		if !visit(x, length, kind, encoded[position:position+size]) {
			return
		}
		x, position = x+length, position+size
	}
}

// Draw puts the sprite on the canvas at its own size with its anchor at the point.
func (s *Surface) Draw(sprite *Sprite, anchor image.Point, clip image.Rectangle) {
	clip = clip.Intersect(s.Bounds())
	top, left := anchor.Y-sprite.OriginY, anchor.X-sprite.OriginX
	if !image.Rect(left, top, left+sprite.Width, top+sprite.Height).Overlaps(clip) {
		return
	}
	var above [spriteRowLimit]byte
	first := max(clip.Min.Y-top, 0)
	for row := 0; row < sprite.Height && top+row < clip.Max.Y; row++ {
		y, hidden := top+row, row < first
		sprite.eachRun(row, func(x, length int, kind byte, pixels []byte) bool {
			if kind == 1 {
				return true
			}
			for i := 0; i < length && x+i < spriteRowLimit; i++ {
				at := left + x + i
				inside := at >= clip.Min.X && at < clip.Max.X
				var value byte
				switch kind {
				case 0:
					if hidden || row == first {
						value = above[x+i]
					} else if inside {
						value = s.Pixels[(y-1)*s.Width+at]
					}
				case 2:
					value = pixels[0]
				case 3:
					value = pixels[i]
				}
				if hidden {
					above[x+i] = value
				} else if inside {
					s.Pixels[y*s.Width+at] = value
				}
			}
			return true
		})
	}
}

func (s *Sprite) rowHit(row, x int) bool {
	hit := false
	s.eachRun(row, func(_, length int, kind byte, _ []byte) bool {
		x -= length
		if x < 1 {
			hit = kind != 1
			return false
		}
		return true
	})
	return hit
}

// Hit tests a point against the sprite's opaque runs at its own size.
func (s *Sprite) Hit(anchor, point image.Point) bool {
	top, left := anchor.Y-s.OriginY, anchor.X-s.OriginX
	if !point.In(image.Rect(left, top, left+s.Width, top+s.Height)) {
		return false
	}
	return s.rowHit(point.Y-top, point.X-left)
}

func (s *Sprite) scaledRect(anchor image.Point, size image.Point) image.Rectangle {
	top, left := anchor.Y-s.OriginY*size.Y/s.Height, anchor.X-s.OriginX*size.X/s.Width
	return image.Rect(left, top, left+size.X, top+size.Y)
}

// HitScaled tests a point against the sprite's opaque runs at a drawn size.
func (s *Sprite) HitScaled(anchor, size, point image.Point) bool {
	if size.X < 1 || size.Y < 1 {
		return false
	}
	area := s.scaledRect(anchor, size)
	if !point.In(area) {
		return false
	}
	return s.rowHit((point.Y-area.Min.Y)*s.Height/size.Y, (point.X-area.Min.X)*s.Width/size.X)
}

// DepthMask is the set view's occlusion table: a row offset table, then per row a run count and
// (length, depth) pairs. An empty mask hides nothing.
type DepthMask []byte

type maskSpan struct{ start, end int }

// spans lists the visible stretches of view row y between from and to for one depth bucket, in
// coordinates shifted by offset.
func (m DepthMask) spans(y, offset, from, to, bucket int) []maskSpan {
	if len(m) == 0 {
		return []maskSpan{{from, to}}
	}
	if y < 0 || y*2+2 > len(m) {
		return nil
	}
	at := int(binary.LittleEndian.Uint16(m[y*2:]))
	if at >= len(m) {
		return nil
	}
	var spans []maskSpan
	x := offset
	for index, count := 0, int(m[at]); index < count && at+2 < len(m); index, at = index+1, at+2 {
		if x >= to {
			break
		}
		next := x + int(m[at+1])
		if bucket <= int(m[at+2]) {
			start, end := max(x, from), min(next, to)
			if start < end {
				if last := len(spans) - 1; last >= 0 && spans[last].end == start {
					spans[last].end = end
				} else {
					spans = append(spans, maskSpan{start, end})
				}
			}
		}
		x = next
	}
	return spans
}

// Visible reports whether a view point is in front of the set at the depth bucket.
func (m DepthMask) Visible(point image.Point, size image.Point, bucket int) bool {
	if point.X < 0 || point.Y < 0 || point.X >= size.X || point.Y >= size.Y {
		return false
	}
	return len(m.spans(point.Y, 0, point.X, point.X+1, bucket)) > 0
}

type scaledSpan struct{ sourceStart, sourceEnd, start, end int }

// spanEdge moves one span edge across the drawn rows between two sprite rows, so an enlarged
// sprite keeps a smooth outline.
type spanEdge struct{ current, from, to, rise, run, err, life int }

type scaledRow struct {
	pixels [spriteRowLimit]byte
	spans  []scaledSpan
}

type spriteScaler struct {
	sprite     *Sprite
	width      int
	sourceEdge []int
	destEdge   []int
	rows       [8]scaledRow
	edges      []spanEdge
}

func scaleEdges(source, dest int) (sourceEdge, destEdge []int) {
	sourceEdge, destEdge = make([]int, source+2), make([]int, dest+2)
	small, large, smallEdge, largeEdge := source, dest, sourceEdge, destEdge
	if source > dest {
		small, large, smallEdge, largeEdge = dest, source, destEdge, sourceEdge
	}
	err, index := -large, 0
	for at := 0; at < large; at++ {
		if err > 0 {
			index++
			smallEdge[index] = at + 1
			err -= 2 * large
		}
		if source > dest && at+1 == large {
			break
		}
		largeEdge[at+1] = index
		err += 2 * small
	}
	smallEdge[small] = large
	return sourceEdge, destEdge
}

// decode expands one sprite row into a ring slot; copied runs read the slot above.
func (s *spriteScaler) decode(row, slot, above int) {
	target, source := &s.rows[slot], &s.rows[above]
	target.spans = target.spans[:0]
	start := 0
	flush := func(end int) {
		if end > start {
			target.spans = append(target.spans, scaledSpan{sourceStart: start, sourceEnd: end - 1})
		}
	}
	end := 0
	s.sprite.eachRun(row, func(x, length int, kind byte, pixels []byte) bool {
		end = min(x+length, spriteRowLimit)
		switch kind {
		case 0:
			copy(target.pixels[x:end], source.pixels[x:end])
		case 1:
			flush(x)
			start = end
		case 2:
			for at := x; at < end; at++ {
				target.pixels[at] = pixels[0]
			}
		case 3:
			copy(target.pixels[x:end], pixels)
		}
		return true
	})
	flush(end)
	shrink := s.sprite.Width > s.width
	for index := range target.spans {
		span := &target.spans[index]
		span.sourceEnd = min(span.sourceEnd, s.sprite.Width-1)
		span.start = s.sourceEdge[span.sourceStart]
		span.end = s.sourceEdge[span.sourceEnd+1] - 1
		if shrink {
			span.end = s.sourceEdge[span.sourceEnd]
		}
	}
}

func (s *spriteScaler) edge(value int) int {
	if value < 0 {
		return s.edges[-value-1].current
	}
	return value
}

func (s *spriteScaler) addEdge(from, to, run, life int) int {
	from = s.edge(from)
	index := 0
	for index < len(s.edges) && s.edges[index].life != 0 {
		index++
	}
	if index == len(s.edges) {
		s.edges = append(s.edges, spanEdge{})
	}
	rise := absInt(to - from)
	s.edges[index] = spanEdge{current: from, from: from, to: to, rise: rise, run: run, err: 2*rise - run, life: life}
	return -1 - index
}

func (s *spriteScaler) ageEdges() {
	for index := range s.edges {
		if s.edges[index].life != 0 {
			s.edges[index].life--
		}
	}
	for len(s.edges) > 0 && s.edges[len(s.edges)-1].life == 0 {
		s.edges = s.edges[:len(s.edges)-1]
	}
}

func (s *spriteScaler) stepEdges() {
	for index := range s.edges {
		edge := &s.edges[index]
		if edge.life == 0 {
			continue
		}
		for edge.err >= 0 && edge.run > 0 {
			if edge.from < edge.to {
				edge.current++
			} else {
				edge.current--
			}
			edge.err -= 2 * edge.run
		}
		edge.err += 2 * edge.rise
	}
}

// matchEdge finds the span of another row whose edge is nearest: exact returns its index, near
// returns where the edge should move to.
func (s *spriteScaler) matchEdge(spans []scaledSpan, start, end int, leading bool, limit int) (index, target int, exact, near bool) {
	best := 8
	for at, span := range spans {
		if span.sourceStart > end || start > span.sourceEnd {
			continue
		}
		distance := end - span.sourceEnd
		if leading {
			distance = start - span.sourceStart
		}
		distance = max(min(distance, limit), -limit)
		size := absInt(distance)
		if size >= best {
			continue
		}
		best, index = size, at
		if leading {
			target = s.sourceEdge[start-distance]
		} else {
			target = s.sourceEdge[end-distance+1] - 1
		}
		if size == 0 {
			return index, target, true, false
		}
	}
	return index, target, false, best < 8
}

// blendEdges links the edges of the current row's spans to the rows below it.
func (s *spriteScaler) blendEdges(repeats *[8]int, current, end int) {
	s.ageEdges()
	order := make([]int, 0, 8)
	for slot := current; ; {
		order = append(order, slot)
		if slot = (slot + 1) & 7; slot == end || len(order) == 8 {
			break
		}
	}
	spans := s.rows[current].spans
	for index := range spans {
		span := &spans[index]
		starts, ends := []*int{&span.start}, []*int{&span.end}
		startDone, endDone := false, false
		run := repeats[current]
		for depth := 1; depth < len(order) && !(startDone && endDone); depth++ {
			below := s.rows[order[depth]].spans
			if !startDone {
				limit := 7
				if index > 0 {
					limit = span.sourceStart - spans[index-1].sourceEnd
				}
				at, target, exact, near := s.matchEdge(below, span.sourceStart, span.sourceEnd, true, limit)
				if exact {
					starts = append(starts, &below[at].start)
				} else {
					if near {
						edge := s.addEdge(span.start, target, run, depth)
						for _, value := range starts {
							*value = edge
						}
					}
					startDone = true
				}
			}
			if !endDone {
				limit := 7
				if index < len(spans)-1 {
					limit = spans[index+1].sourceStart - span.sourceEnd
				}
				at, target, exact, near := s.matchEdge(below, span.sourceStart, span.sourceEnd, false, limit)
				if exact {
					ends = append(ends, &below[at].end)
				} else {
					if near {
						edge := s.addEdge(span.end, target, run, depth)
						for _, value := range ends {
							*value = edge
						}
					}
					endDone = true
				}
			}
			run += repeats[order[depth]]
		}
	}
}

// resample draws source pixels over dest pixels with the engine's integer stepping.
func resample(source, dest []byte) {
	from, to := len(source), len(dest)
	take := func(at int) byte { return source[min(at, from-1)] }
	if from == to {
		copy(dest, source)
		return
	}
	if from > to {
		ratio, rest := from/to, from%to
		if ratio == 1 {
			step := (to*2 - from) * 2
			err := step >> 1
			for x, at := 0, 0; x < to; x++ {
				if err < 0 {
					dest[x], at, err = take(at+1), at+2, err+step
				} else {
					dest[x], at, err = take(at), at+1, err+(to-from)*2
				}
			}
			return
		}
		at := ratio >> 1
		if rest == 0 {
			for x := range dest {
				dest[x], at = take(at), at+ratio
			}
			return
		}
		step := ((ratio+1)*to - from) * 2
		err := step >> 1
		for x := range dest {
			if err < 0 {
				dest[x], at, err = take(at+1), at+ratio+1, err+step
			} else {
				dest[x], at, err = take(at), at+ratio, err+(ratio*to-from)*2
			}
		}
		return
	}
	ratio, rest := to/from, to%from
	x := 0
	emit := func(value byte, count int) {
		for ; count > 0 && x < to; count-- {
			dest[x], x = value, x+1
		}
	}
	if rest == 0 {
		for _, value := range source {
			emit(value, ratio)
		}
		return
	}
	step := (from*ratio - to) * 2
	err := step
	for _, value := range source {
		if err < 0 {
			emit(value, ratio+1)
			err += ((ratio+1)*from - to) * 2
		} else {
			emit(value, ratio)
			err += step
		}
	}
}

// drawRow draws the parts of a decoded row that the mask leaves visible.
func (s *spriteScaler) drawRow(target []byte, slot int, visible []maskSpan) {
	row, shrink := &s.rows[slot], s.sprite.Width > s.width
	for _, span := range row.spans {
		start, end := s.edge(span.start), s.edge(span.end)
		for _, open := range visible {
			left, right := max(start, open.start), min(end, open.end-1)
			sourceLeft, sourceRight := s.destEdge[open.start], s.destEdge[open.end-1]
			if shrink {
				sourceRight = s.destEdge[open.end] - 1
			}
			sourceLeft, sourceRight = max(span.sourceStart, sourceLeft), min(span.sourceEnd, sourceRight)
			if left <= right && sourceLeft <= sourceRight {
				resample(row.pixels[sourceLeft:sourceRight+1], target[left:right+1])
			}
		}
	}
}

// DrawScaled draws the sprite at a size with its anchor at the point, hidden where the set's
// depth mask is nearer than the bucket.
func (s *Surface) DrawScaled(sprite *Sprite, anchor, size image.Point, mask DepthMask, bucket int) {
	if size.X < 1 || size.Y < 1 {
		return
	}
	area := sprite.scaledRect(anchor, size)
	if !area.Overlaps(s.Bounds()) {
		return
	}
	scaler := &spriteScaler{sprite: sprite, width: size.X}
	scaler.sourceEdge, scaler.destEdge = scaleEdges(sprite.Width, size.X)
	rows, sourceRows, y, row := size.Y, sprite.Height, area.Min.Y, 0
	if skipped := -area.Min.Y; skipped > 0 {
		rows -= skipped
		row = skipped * sprite.Height / size.Y
		for index := 0; index < row; index++ {
			scaler.decode(index, 0, 0)
		}
		sourceRows, y = sourceRows-row, 0
	}
	if below := area.Max.Y - s.Height; below > 0 {
		rows -= below
		sourceRows -= below * sprite.Height / size.Y
	}
	from, to := max(-area.Min.X, 0), size.X-max(area.Max.X-s.Width, 0)
	line := make([]byte, size.X)
	draw := func(slot int) {
		if y >= 0 && y < s.Height {
			visible := mask.spans(y, -area.Min.X, from, to, bucket)
			if len(visible) > 0 {
				left := area.Min.X + from
				view := s.Pixels[y*s.Width+left : y*s.Width+area.Min.X+to]
				copy(line[from:to], view)
				scaler.drawRow(line, slot, visible)
				copy(view, line[from:to])
			}
		}
		y++
	}
	next := func(slot, above int) {
		if row < sprite.Height {
			scaler.decode(row, slot, above)
		}
		row++
	}
	total := rows
	switch {
	case total < 1 || sourceRows < 1:
	case sourceRows < total>>1:
		scaler.enlarge(total, sourceRows, next, draw)
	case sourceRows < total:
		step := 2*total - 2*sourceRows
		for err := sourceRows - step; rows > 0; err -= step {
			repeat := 1
			for ; err < 0; err += 2 * sourceRows {
				repeat++
			}
			next(0, 0)
			for ; repeat > 0 && rows > 0; repeat, rows = repeat-1, rows-1 {
				draw(0)
			}
		}
	default:
		for err := 2*total - sourceRows; rows > 0; rows, err = rows-1, err-2*sourceRows+2*total {
			next(0, 0)
			for ; err < 0; err += 2 * total {
				next(0, 0)
			}
			draw(0)
		}
	}
}

// enlarge draws a sprite at more than twice its height, blending span edges between its rows.
func (s *spriteScaler) enlarge(total, sourceRows int, next func(slot, above int), draw func(slot int)) {
	var repeats [8]int
	err, slot, left, rows := -total, 0, sourceRows, total
	read := func() {
		count := 0
		for {
			count++
			if err += sourceRows; err >= 0 {
				break
			}
		}
		err -= total
		repeats[slot] = count
		next(slot, (slot+7)&7)
		slot, left = (slot+1)&7, left-1
	}
	for left > 0 && slot < 7 {
		read()
	}
	for current := 0; rows > 0; current = (current + 1) & 7 {
		if left > 0 {
			read()
		}
		s.blendEdges(&repeats, current, slot)
		for repeat := 0; repeat < repeats[current] && rows > 0; repeat, rows = repeat+1, rows-1 {
			draw(current)
			s.stepEdges()
		}
		if repeats[current] == 0 {
			return
		}
	}
}
