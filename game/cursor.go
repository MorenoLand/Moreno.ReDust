package game

import (
	"image"
	"image/color"
	"sync"
)

const cursorSize = 32

// cursorState is the pointer picture the scripts chose.
type cursorState struct {
	name   string
	hidden bool
}

type pointer struct {
	lock  sync.Mutex
	state cursorState
}

func (p *pointer) set(change func(*cursorState)) {
	p.lock.Lock()
	change(&p.state)
	p.lock.Unlock()
}

func (p *pointer) get() cursorState {
	p.lock.Lock()
	defer p.lock.Unlock()
	return p.state
}

// cursorShape is an outlined pointer: closed outlines as x,y pairs and the point that clicks.
type cursorShape struct {
	hotspot  image.Point
	outlines [][]int
	round    int
}

var cursorShapes = map[string]cursorShape{
	"arrow":    {hotspot: image.Pt(2, 4), outlines: [][]int{{2, 4, 2, 20, 6, 16, 10, 25, 13, 24, 9, 15, 15, 15}}},
	"touch":    {hotspot: image.Pt(14, 9), outlines: [][]int{{13, 9, 16, 9, 16, 16, 24, 18, 24, 26, 21, 29, 13, 29, 8, 22, 10, 20, 13, 22}}},
	"hand":     {hotspot: image.Pt(15, 14), outlines: [][]int{{9, 9, 11, 9, 12, 14, 13, 6, 15, 6, 16, 14, 17, 6, 19, 6, 20, 14, 21, 9, 23, 9, 24, 21, 20, 27, 13, 27, 6, 19, 7, 17, 10, 19}}},
	"fist":     {hotspot: image.Pt(16, 16), outlines: [][]int{{9, 12, 11, 10, 22, 10, 24, 12, 24, 20, 21, 25, 13, 25, 7, 19, 7, 16, 9, 16}, {13, 10, 13, 15}, {17, 10, 17, 15}, {21, 10, 21, 15}}},
	"goleft":   {hotspot: image.Pt(13, 13), outlines: [][]int{{5, 14, 13, 7, 13, 11, 20, 11, 23, 14, 23, 24, 17, 24, 17, 17, 13, 17, 13, 21}}},
	"goright":  {hotspot: image.Pt(18, 14), outlines: [][]int{{26, 14, 18, 7, 18, 11, 11, 11, 8, 14, 8, 24, 14, 24, 14, 17, 18, 17, 18, 21}}},
	"gostrait": {hotspot: image.Pt(15, 16), outlines: [][]int{{15, 6, 23, 15, 18, 15, 18, 25, 12, 25, 12, 15, 7, 15}}},
	"sight":    {hotspot: image.Pt(16, 15), outlines: [][]int{{16, 3, 16, 12}, {16, 18, 16, 27}, {4, 15, 13, 15}, {19, 15, 28, 15}}, round: 8},
	"watch":    {hotspot: image.Pt(16, 16), outlines: [][]int{{12, 3, 20, 3, 21, 9, 11, 9}, {11, 23, 21, 23, 20, 29, 12, 29}, {16, 16, 16, 11}, {16, 16, 20, 16}}, round: 8},
}

// picture draws the shape white with a black edge.
func (s cursorShape) picture() *image.RGBA {
	picture, white, black := image.NewRGBA(image.Rect(0, 0, cursorSize, cursorSize)), color.RGBA{255, 255, 255, 255}, color.RGBA{0, 0, 0, 255}
	for _, outline := range s.outlines {
		for y := range cursorSize {
			for x := range cursorSize {
				if len(outline) > 4 && insideOutline(outline, x, y) {
					picture.SetRGBA(x, y, white)
				}
			}
		}
	}
	for y := range cursorSize {
		for x := range cursorSize {
			dx, dy := x-s.hotspot.X, y-s.hotspot.Y
			if distance := dx*dx + dy*dy; s.round > 0 && distance <= s.round*s.round {
				picture.SetRGBA(x, y, white)
				if distance >= (s.round-1)*(s.round-1) {
					picture.SetRGBA(x, y, black)
				}
			}
		}
	}
	for _, outline := range s.outlines {
		for index := 0; index < len(outline); index += 2 {
			next := (index + 2) % len(outline)
			dx, dy := outline[next]-outline[index], outline[next+1]-outline[index+1]
			steps := max(dx, -dx, dy, -dy, 1)
			for step := range steps + 1 {
				picture.SetRGBA(outline[index]+dx*step/steps, outline[index+1]+dy*step/steps, black)
			}
		}
	}
	return picture
}

func insideOutline(outline []int, x, y int) (inside bool) {
	for index, last := 0, len(outline)-2; index < len(outline); last, index = index, index+2 {
		ax, ay, bx, by := outline[index], outline[index+1], outline[last], outline[last+1]
		if (ay > y) != (by > y) && x < (bx-ax)*(y-ay)/(by-ay)+ax {
			inside = !inside
		}
	}
	return inside
}
