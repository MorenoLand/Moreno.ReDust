package render

import (
	"fmt"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
)

// substituteTextPixelSize is the em size in pixels when drawstring's nHeight is
// zero. FUN_0042CE00 then passes CreateFontA a height of zero, which makes GDI
// choose its default size. That default is not decoded, so this value is a guess.
const substituteTextPixelSize = 11

// substituteFaceKey selects one of the two bundled faces at one pixel size.
type substituteFaceKey struct {
	bold bool
	px   int
}

var substituteFaces = struct {
	mu    sync.Mutex
	faces map[substituteFaceKey]font.Face
}{faces: map[substituteFaceKey]font.Face{}}

// TextFace is the face drawstring writes in; a zero height is its usual size.
func TextFace(bold bool, height int32) (font.Face, error) {
	if height == 0 {
		return substituteFace(bold, substituteTextPixelSize)
	}
	return substituteFace(bold, int(max(height, -height)))
}

// substituteFace returns the bundled face at the given pixel size, parsing it
// once per size.
func substituteFace(bold bool, px int) (font.Face, error) {
	substituteFaces.mu.Lock()
	defer substituteFaces.mu.Unlock()
	key := substituteFaceKey{bold: bold, px: px}
	if face, ok := substituteFaces.faces[key]; ok {
		return face, nil
	}
	data := goregular.TTF
	if bold {
		data = gobold.TTF
	}
	parsed, err := opentype.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("parse substitute drawstring face: %w", err)
	}
	face, err := opentype.NewFace(parsed, &opentype.FaceOptions{Size: float64(px), DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return nil, fmt.Errorf("make substitute drawstring face: %w", err)
	}
	substituteFaces.faces[key] = face
	return face, nil
}
