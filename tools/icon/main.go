// Command icon renders AE Mail's application icon at 1024x1024.
package main

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

const size = 1024
const ss = 4

func main() {
	img := render(size * ss)
	out := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, a uint32
			for dy := 0; dy < ss; dy++ {
				for dx := 0; dx < ss; dx++ {
					c := img.RGBAAt(x*ss+dx, y*ss+dy)
					r += uint32(c.R)
					g += uint32(c.G)
					b += uint32(c.B)
					a += uint32(c.A)
				}
			}
			n := uint32(ss * ss)
			out.SetRGBA(x, y, color.RGBA{uint8(r / n), uint8(g / n), uint8(b / n), uint8(a / n)})
		}
	}
	f, err := os.Create("resources/icon.png")
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if err := png.Encode(f, out); err != nil {
		panic(err)
	}
}

func render(s int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, s, s))
	margin := float64(s) * 0.02
	radius := float64(s) * 0.23
	bg1 := color.RGBA{0x4f, 0x8c, 0xff, 0xff}
	bg2 := color.RGBA{0x1b, 0x3f, 0x9e, 0xff}
	for y := 0; y < s; y++ {
		for x := 0; x < s; x++ {
			fx, fy := float64(x), float64(y)
			if !insideRoundRect(fx, fy, margin, margin, float64(s)-2*margin, float64(s)-2*margin, radius) {
				continue
			}
			t := (fx + fy) / (2 * float64(s))
			img.SetRGBA(x, y, lerp(bg1, bg2, t))
		}
	}
	// Envelope body.
	left := float64(s) * 0.19
	right := float64(s) * 0.81
	top := float64(s) * 0.31
	bottom := float64(s) * 0.71
	stroke := float64(s) * 0.038
	white := color.RGBA{0xff, 0xff, 0xff, 0xff}
	drawRoundRectStroke(img, left, top, right, bottom, float64(s)*0.07, stroke, white)
	// Envelope flap.
	drawLine(img, left+stroke*0.9, top+stroke*1.1, (left+right)/2, float64(s)*0.56, stroke, white)
	drawLine(img, (left+right)/2, float64(s)*0.56, right-stroke*0.9, top+stroke*1.1, stroke, white)
	// Amber dot.
	dotX, dotY, dotR := float64(s)*0.765, float64(s)*0.255, float64(s)*0.072
	for y := int(dotY - dotR - 2); y <= int(dotY+dotR+2); y++ {
		for x := int(dotX - dotR - 2); x <= int(dotX+dotR+2); x++ {
			d := math.Hypot(float64(x)-dotX, float64(y)-dotY)
			if d <= dotR {
				img.SetRGBA(x, y, color.RGBA{0xff, 0xb8, 0x6b, 0xff})
			}
		}
	}
	return img
}

func insideRoundRect(x, y, rx, ry, w, h, r float64) bool {
	if x < rx || y < ry || x > rx+w || y > ry+h {
		return false
	}
	cx := math.Max(rx+r, math.Min(x, rx+w-r))
	cy := math.Max(ry+r, math.Min(y, ry+h-r))
	return math.Hypot(x-cx, y-cy) <= r
}

func drawRoundRectStroke(img *image.RGBA, l, t, r, b, radius, stroke float64, c color.RGBA) {
	steps := int((r - l) * 4)
	for i := 0; i <= steps; i++ {
		x := l + (r-l)*float64(i)/float64(steps)
		drawDisc(img, x, t, stroke/2, c)
		drawDisc(img, x, b, stroke/2, c)
	}
	steps = int((b - t) * 4)
	for i := 0; i <= steps; i++ {
		y := t + (b-t)*float64(i)/float64(steps)
		drawDisc(img, l, y, stroke/2, c)
		drawDisc(img, r, y, stroke/2, c)
	}
	// Rounded corners.
	for _, p := range [][2]float64{{l + radius, t + radius}, {r - radius, t + radius}, {l + radius, b - radius}, {r - radius, b - radius}} {
		for a := 0.0; a < math.Pi/2; a += 0.01 {
			var x, y float64
			switch p {
			case [2]float64{l + radius, t + radius}:
				x, y = p[0]-math.Cos(a)*radius, p[1]-math.Sin(a)*radius
			case [2]float64{r - radius, t + radius}:
				x, y = p[0]+math.Cos(a)*radius, p[1]-math.Sin(a)*radius
			case [2]float64{l + radius, b - radius}:
				x, y = p[0]-math.Cos(a)*radius, p[1]+math.Sin(a)*radius
			default:
				x, y = p[0]+math.Cos(a)*radius, p[1]+math.Sin(a)*radius
			}
			drawDisc(img, x, y, stroke/2, c)
		}
	}
}

func drawLine(img *image.RGBA, x1, y1, x2, y2, w float64, c color.RGBA) {
	n := int(math.Hypot(x2-x1, y2-y1)*3) + 1
	for i := 0; i <= n; i++ {
		t := float64(i) / float64(n)
		drawDisc(img, x1+(x2-x1)*t, y1+(y2-y1)*t, w/2, c)
	}
}

func drawDisc(img *image.RGBA, cx, cy, r float64, c color.RGBA) {
	for y := int(cy - r - 1); y <= int(cy+r+1); y++ {
		for x := int(cx - r - 1); x <= int(cx+r+1); x++ {
			if x < 0 || y < 0 || x >= img.Bounds().Dx() || y >= img.Bounds().Dy() {
				continue
			}
			if math.Hypot(float64(x)-cx, float64(y)-cy) <= r {
				img.SetRGBA(x, y, c)
			}
		}
	}
}

func lerp(a, b color.RGBA, t float64) color.RGBA {
	return color.RGBA{
		uint8(float64(a.R) + (float64(b.R)-float64(a.R))*t),
		uint8(float64(a.G) + (float64(b.G)-float64(a.G))*t),
		uint8(float64(a.B) + (float64(b.B)-float64(a.B))*t),
		255,
	}
}
