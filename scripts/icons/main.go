// Command icons draws the FasterNet logo and every icon made from it. Run it from the project folder:
//
//	go run ./scripts/icons
//
// Three connections come in, one arrow goes out. Shapes are in units of a 100 x 100 tile.
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
	"strings"
)

type pt struct{ x, y float64 }

type look struct {
	strands [3]uint32
	arrow   uint32
	zoom    float64
}

const (
	tile   = 0x1b1b1f
	corner = 22.0
	width  = 12.0 // of a strand
	head   = 58.0 // where the arrowhead begins
)

var (
	on      = look{[3]uint32{0x2cc4ea, 0x9a78ff, 0x4fd07f}, 0xffffff, 1}
	off     = look{[3]uint32{0x85858c, 0x85858c, 0x85858c}, 0xc9c9ce, 1}
	tip     = []pt{{head, 23}, {89, 50}, {head, 77}}
	strands = [3][4]pt{strand(20, -width), strand(50, 0), strand(80, width)}
)

func strand(y, d float64) [4]pt {
	return [4]pt{{13, y}, {38, y}, {28, 50 + d}, {head + 1, 50 + d}}
}

func along(c [4]pt, t float64) pt {
	u := 1 - t
	a, b, d, e := u*u*u, 3*u*u*t, 3*u*t*t, t*t*t
	return pt{a*c[0].x + b*c[1].x + d*c[2].x + e*c[3].x, a*c[0].y + b*c[1].y + d*c[2].y + e*c[3].y}
}

func toSegment(p, a, b pt) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	t := max(0, min(1, ((p.x-a.x)*dx+(p.y-a.y)*dy)/(dx*dx+dy*dy)))
	return math.Hypot(p.x-a.x-t*dx, p.y-a.y-t*dy)
}

func toPath(p pt, path []pt) float64 {
	d := math.Inf(1)
	for i := 1; i < len(path); i++ {
		d = min(d, toSegment(p, path[i-1], path[i]))
	}
	return d
}

func toTile(p pt) float64 {
	qx, qy := math.Abs(p.x-50)-50+corner, math.Abs(p.y-50)-50+corner
	return math.Hypot(max(qx, 0), max(qy, 0)) + min(max(qx, qy), 0) - corner
}

// toTip is the distance to the arrowhead, negative inside.
func toTip(p pt) float64 {
	d := math.Inf(-1)
	for i, a := range tip {
		b := tip[(i+1)%len(tip)]
		dx, dy := b.x-a.x, b.y-a.y
		d = max(d, ((p.x-a.x)*dy-(p.y-a.y)*dx)/math.Hypot(dx, dy))
	}
	return d
}

func draw(size int, l look) []byte {
	var paths [3][]pt
	for i, c := range strands {
		for n := range 49 {
			paths[i] = append(paths[i], along(c, float64(n)/48))
		}
	}
	scale := float64(size) / 100
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			q := pt{(float64(x) + 0.5) / scale, (float64(y) + 0.5) / scale}
			p := pt{50 + (q.x-50)/l.zoom, 50 + (q.y-50)/l.zoom}
			c := [3]float64{tile >> 16 & 255, tile >> 8 & 255, tile & 255}
			paint := func(rgb uint32, d float64) { // d < 0 is inside; the edge is one pixel soft
				a := max(0, min(1, 0.5-d*l.zoom*scale))
				for i := range c {
					c[i] += (float64(rgb>>(16-8*i)&255) - c[i]) * a
				}
			}
			for i := range paths {
				paint(l.strands[i], toPath(p, paths[i])-width/2-0.2)
			}
			paint(l.arrow, toTip(p))
			alpha := max(0, min(1, 0.5-toTile(q)*scale))
			img.SetNRGBA(x, y, color.NRGBA{uint8(c[0] + 0.5), uint8(c[1] + 0.5), uint8(c[2] + 0.5), uint8(alpha*255 + 0.5)})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		log.Fatal(err)
	}
	return b.Bytes()
}

// icon fills the tile more at small sizes, where every pixel counts.
func icon(size int, l look) []byte {
	if size <= 48 {
		l.zoom = 1.12
	}
	return draw(size, l)
}

func ico(sizes ...int) []byte {
	var dir, body bytes.Buffer
	binary.Write(&dir, binary.LittleEndian, [3]uint16{0, 1, uint16(len(sizes))})
	for _, n := range sizes {
		p := icon(n, on)
		dir.Write([]byte{byte(n), byte(n), 0, 0}) // 256 is written as 0
		binary.Write(&dir, binary.LittleEndian, [2]uint16{1, 32})
		binary.Write(&dir, binary.LittleEndian, [2]uint32{uint32(len(p)), uint32(6 + 16*len(sizes) + body.Len())})
		body.Write(p)
	}
	return append(dir.Bytes(), body.Bytes()...)
}

func svg() []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 100 100\" fill=\"none\" stroke-width=\"%g\" stroke-linecap=\"round\">\n", width)
	fmt.Fprintf(&b, "  <rect width=\"100\" height=\"100\" rx=\"%g\" fill=\"#%06x\"/>\n", corner, tile)
	for i, c := range strands {
		fmt.Fprintf(&b, "  <path d=\"M%g %gC%g %g %g %g %g %g\" stroke=\"#%06x\"/>\n", c[0].x, c[0].y, c[1].x, c[1].y, c[2].x, c[2].y, c[3].x, c[3].y, on.strands[i])
	}
	fmt.Fprintf(&b, "  <path d=\"M%g %gL%g %gL%g %gZ\" fill=\"#%06x\"/>\n</svg>\n", tip[0].x, tip[0].y, tip[1].x, tip[1].y, tip[2].x, tip[2].y, on.arrow)
	return []byte(b.String())
}

func main() {
	files := map[string][]byte{
		"assets/logo.png": draw(512, on), "docs/icon.png": draw(512, on), "internal/ui/web/logo.png": draw(128, on),
		"internal/icon/icon_on.png": icon(32, on), "internal/icon/icon_off.png": icon(32, off),
		"assets/faster-net.ico":                                ico(16, 20, 24, 32, 40, 48, 64, 128, 256),
		"packaging/icons/hicolor/scalable/apps/faster-net.svg": svg(),
	}
	for _, n := range []int{16, 32, 48, 64, 128, 256, 512} {
		files[fmt.Sprintf("packaging/icons/hicolor/%dx%d/apps/faster-net.png", n, n)] = icon(n, on)
	}
	for _, n := range []int{16, 32, 48, 128} {
		files[fmt.Sprintf("extensions/fasternet-turbo/icons/icon-%d.png", n)] = icon(n, on)
	}
	for path, b := range files {
		if err := os.WriteFile(path, b, 0o644); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Println(len(files), "files written")
}
