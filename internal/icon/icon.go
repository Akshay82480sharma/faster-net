// Package icon provides the FasterNet v3.0 tray and application icons.
package icon

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"math"
)

//go:embed icon_on.png
var iconOnPNG []byte

//go:embed icon_off.png
var iconOffPNG []byte

const size = 32

// PNG returns the FasterNet v3.0 tray icon PNG: vibrant when on, muted when off.
func PNG(on bool) []byte {
	if on {
		return iconOnPNG
	}
	return iconOffPNG
}

// ICO wraps the PNG in an .ico container, which is what Windows wants.
func ICO(on bool) []byte {
	p := PNG(on)
	var ico bytes.Buffer
	binary.Write(&ico, binary.LittleEndian, [3]uint16{0, 1, 1}) // ICONDIR: reserved, type=icon, count=1
	ico.Write([]byte{size, size, 0, 0})                         // width, height, colors, reserved
	binary.Write(&ico, binary.LittleEndian, [2]uint16{1, 32})   // planes, bit depth
	binary.Write(&ico, binary.LittleEndian, uint32(len(p)))
	binary.Write(&ico, binary.LittleEndian, uint32(22)) // image offset: 6 + 16
	ico.Write(p)
	return ico.Bytes()
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

func distToSeg(px, py, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	t := 0.0 // a segment of no length is a dot
	if l := dx*dx + dy*dy; l > 0 {
		t = clamp01(((px-ax)*dx + (py-ay)*dy) / l)
	}
	return math.Hypot(px-(ax+t*dx), py-(ay+t*dy))
}
