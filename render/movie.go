package render

import (
	"encoding/binary"
	"fmt"
	"math/bits"
)

const movieDescriptorSize = 0x50

type MovieFrameDescriptor struct {
	Mode          uint16
	State         uint16
	Duration      int32
	ResourceIndex uint32
	Rect          [4]int16
	Raw           [movieDescriptorSize]byte
	Events        []MovieFrameEvent
}

type MovieFrameEvent struct {
	Type     int16
	Rect     [4]int16
	Argument uint32
	Target   int16
	Payload  []byte
	Raw      []byte
}

type MoviePixels struct {
	Width    int
	Height   int
	Pitch    int
	Consumed int
	Pixels   []byte
}

var movieEntropySteps = [16]byte{8, 8, 8, 8, 8, 8, 8, 7, 6, 5, 4, 3, 2, 1, 0, 0}

func BlackPaletteRaw() []byte { return make([]byte, 0x800) }

func DecodeMoviePixels(data, previous []byte) (MoviePixels, error) {
	data = append(data[:len(data):len(data)], make([]byte, 8)...)
	if len(data) < 4 {
		return MoviePixels{}, fmt.Errorf("movie frame payload is shorter than its dimensions")
	}
	height, width := int(binary.LittleEndian.Uint16(data[:2])), int(binary.LittleEndian.Uint16(data[2:4]))
	if height == 0 || width == 0 {
		return MoviePixels{}, fmt.Errorf("movie frame dimensions are invalid: %dx%d", width, height)
	}
	pitch := (width + 3) &^ 3
	pixels := make([]byte, pitch*height)
	if len(previous) != 0 {
		if len(previous) < len(pixels) {
			return MoviePixels{}, fmt.Errorf("previous movie frame has %d pixels, want at least %d", len(previous), len(pixels))
		}
		copy(pixels, previous[:len(pixels)])
	}
	position := 4
	destination := 0
	for row := 0; row < height; row++ {
		if position >= len(data) {
			return MoviePixels{}, fmt.Errorf("movie frame ended before row %d", row)
		}
		command := data[position]
		position++
		if command == 4 {
			if width > len(data)-position {
				return MoviePixels{}, fmt.Errorf("movie raw row %d exceeds its payload", row)
			}
			if destination < 0 || destination+width > len(pixels) {
				return MoviePixels{}, fmt.Errorf("movie raw row %d exceeds its destination", row)
			}
			copy(pixels[destination:destination+width], data[position:position+width])
			position += width
			destination += pitch
			continue
		}
		if command == 40 {
			destination += pitch
			continue
		}
		delta, ok := movieRowDelta(command)
		if !ok {
			return MoviePixels{}, fmt.Errorf("movie row %d has unsupported command 0x%02x at byte %d with destination %d", row, command, position-1, destination)
		}
		reference := destination + delta*pitch
		if command >= 44 {
			if reference < 0 || reference+width > len(pixels) {
				return MoviePixels{}, fmt.Errorf("movie row %d references pixels outside the frame", row)
			}
			copy(pixels[destination:destination+width], pixels[reference:reference+width])
			destination += pitch
			continue
		}
		var err error
		position, err = decodeMovieRuns(data, position, pixels, &destination, reference, width)
		if err != nil {
			return MoviePixels{Width: width, Height: height, Pitch: pitch, Consumed: position, Pixels: pixels}, fmt.Errorf("movie row %d: %w", row, err)
		}
		destination += pitch - width
	}
	return MoviePixels{Width: width, Height: height, Pitch: pitch, Consumed: position, Pixels: pixels}, nil
}

func movieRowDelta(command byte) (int, bool) {
	switch {
	case command >= 8 && command <= 20 && command&3 == 0:
		return int(command/4) - 6, true
	case command >= 24 && command <= 36 && command&3 == 0:
		return int(command/4) - 5, true
	case command >= 44 && command <= 56 && command&3 == 0:
		return int(command/4) - 15, true
	case command >= 60 && command <= 72 && command&3 == 0:
		return int(command/4) - 14, true
	default:
		return 0, false
	}
}

func decodeMovieRuns(data []byte, position int, pixels []byte, destinationPtr *int, reference, width int) (int, error) {
	destination := *destinationPtr
	defer func() { *destinationPtr = destination }()
	remaining := width
	trace := make([]string, 0, 12)
	for remaining > 0 {
		if position >= len(data) {
			return position, fmt.Errorf("run stream ended with %d pixels remaining", remaining)
		}
		tokenOffset := position
		token := data[position]
		position++
		length := int(token >> 3)
		if length == 0 {
			if position >= len(data) {
				return position, fmt.Errorf("extended run length is missing")
			}
			length = int(data[position]) + 32
			position++
		}
		trace = append(trace, fmt.Sprintf("%d:%02x:%d:%d", tokenOffset, token, destination, length))
		if len(trace) > 12 {
			trace = trace[1:]
		}
		destinationEnd := destination + length
		switch token & 7 {
		case 0:
			if position >= len(data) || destination < 0 || destination >= len(pixels) {
				return position, fmt.Errorf("adaptive run starts outside the frame")
			}
			pixels[destination] = data[position]
			position++
			if length > 1 {
				var err error
				position, err = decodeMovieEntropy(data, position, pixels, destination+1, destination, length-1)
				if err != nil {
					return position, fmt.Errorf("entropy seed run: %w; runs %v", err, trace)
				}
			}
		case 1:
			var err error
			position, err = decodeMovieEntropy(data, position, pixels, destination, reference, length)
			if err != nil {
				return position, fmt.Errorf("entropy run: %w; runs %v", err, trace)
			}
		case 2:
		case 3:
			if reference < 0 || reference+length > len(pixels) || destinationEnd > len(pixels) {
				return position, fmt.Errorf("reference copy leaves the frame")
			}
			copy(pixels[destination:destinationEnd], pixels[reference:reference+length])
		case 4:
			if destination == 0 || destinationEnd > len(pixels) {
				return position, fmt.Errorf("repeated pixel is unavailable")
			}
			color := pixels[destination-1]
			for i := 0; i < length; i++ {
				pixels[destination+i] = color
			}
		case 5:
			var err error
			position, remaining, err = copyMovieLiteral(data, position, pixels, destination, length, remaining)
			if err != nil {
				return position, err
			}
			destination += length
			reference += length
			continue
		case 6:
			if position >= len(data) || destinationEnd > len(pixels) {
				return position, fmt.Errorf("solid run exceeds its source or destination")
			}
			color := data[position]
			position++
			for i := 0; i < length; i++ {
				pixels[destination+i] = color
			}
		case 7:
			if position+2 > len(data) {
				return position, fmt.Errorf("back-reference distance is missing")
			}
			distance := int(binary.LittleEndian.Uint16(data[position : position+2]))
			position += 2
			source := destination - distance
			if source < 0 || destinationEnd > len(pixels) {
				return position, fmt.Errorf("back-reference distance %d at pixel %d from token 0x%02x at byte %d leaves the frame; runs %v", distance, destination, token, tokenOffset, trace)
			}
			for i := 0; i < length; i++ {
				pixels[destination+i] = pixels[source+i]
			}
		}
		destination += length
		reference += length
		remaining -= length
	}
	return position, nil
}

func copyMovieLiteral(data []byte, position int, pixels []byte, destination, length, remaining int) (int, int, error) {
	if position+length > len(data) || destination+length > len(pixels) {
		return position, remaining, fmt.Errorf("literal run exceeds its source or destination")
	}
	copy(pixels[destination:destination+length], data[position:position+length])
	return position + length, remaining - length, nil
}

func decodeMovieEntropy(data []byte, position int, pixels []byte, destination, reference, count int) (int, error) {
	if count == 0 {
		return position, nil
	}
	if position+4 > len(data) {
		return position, fmt.Errorf("entropy state at byte %d needs 4 bytes, payload has %d", position, len(data))
	}
	rangeWord := binary.BigEndian.Uint16(data[position : position+2])
	codeWord := binary.BigEndian.Uint16(data[position+2 : position+4])
	input := position + 4
	bitCount := 16
	for remaining := count; remaining > 0; remaining-- {
		msb := bits.Len16(rangeWord) - 1
		var pixel byte
		shift := 16
		switch {
		case msb < 0, msb < 8:
			base, err := moviePixelAt(pixels, reference)
			if err != nil {
				return position, err
			}
			pixel = byte(byte(rangeWord) + base)
			rangeWord = rangeWord&0xff00 | uint16(pixel)
		case msb == 15:
			var err error
			pixel, err = moviePixelAt(pixels, reference)
			if err != nil {
				return position, err
			}
			shift = 1
		default:
			index := msb - 1
			if index < 0 || index >= len(movieEntropySteps) {
				return position, fmt.Errorf("entropy context %d is invalid", index)
			}
			base, err := moviePixelAt(pixels, reference)
			if err != nil {
				return position, err
			}
			step := movieEntropySteps[index]
			if rangeWord&(1<<index) == 0 {
				pixel = base - step
			} else {
				pixel = base + step
			}
			shift = int(step) + 2
		}
		if destination < 0 || destination >= len(pixels) {
			return position, fmt.Errorf("entropy destination is outside the frame")
		}
		pixels[destination] = pixel
		destination++
		reference++
		for shift > 0 {
			if bitCount == 0 {
				if input+2 > len(data) {
					return position, fmt.Errorf("entropy word at byte %d needs 2 bytes, payload has %d, bitCount=%d shift=%d decoded=%d/%d", input, len(data), bitCount, shift, count-remaining, count)
				}
				codeWord = binary.BigEndian.Uint16(data[input : input+2])
				input += 2
				bitCount = 16
			}
			take := shift
			if take > bitCount {
				take = bitCount
			}
			rangeWord = movieShiftDouble(rangeWord, codeWord, take)
			codeWord <<= take
			bitCount -= take
			shift -= take
		}
		if bitCount == 0 && (msb != 15 || remaining > 1) {
			if input+2 > len(data) {
				return position, fmt.Errorf("entropy word at byte %d needs 2 bytes, payload has %d, bitCount=%d shift=%d decoded=%d/%d", input, len(data), bitCount, shift, count-remaining+1, count)
			}
			codeWord = binary.BigEndian.Uint16(data[input : input+2])
			input += 2
			bitCount = 16
		}
	}
	consumed := input - 2
	if bitCount >= 8 {
		consumed--
	}
	if bitCount == 16 {
		consumed--
	}
	if consumed < 0 || consumed > len(data) {
		return position, fmt.Errorf("entropy byte cursor %d is outside its stream", consumed)
	}
	return consumed, nil
}

func moviePixelAt(pixels []byte, index int) (byte, error) {
	if index < 0 || index >= len(pixels) {
		return 0, fmt.Errorf("movie reference pixel %d is outside the frame", index)
	}
	return pixels[index], nil
}

func movieShiftDouble(destination, source uint16, count int) uint16 {
	if count == 0 {
		return destination
	}
	if count == 16 {
		return source
	}
	return destination<<count | source>>(16-count)
}
