package demo

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math"
)

// scene describes a synthetic landscape: a gradient sky, a sun or moon and ridges.
type scene struct {
	skyTop, skyBottom color.RGBA
	sun               color.RGBA
	sunX, sunY, sunR  float64 // as a fraction of the width and height
	ridges            []ridge
	water             bool // reflection in the lower half
}

type ridge struct {
	color     color.RGBA
	base      float64 // average height, as a fraction of the height
	amplitude float64
	freq      float64
	phase     float64
}

func mix(a, b color.RGBA, t float64) color.RGBA {
	l := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t) }
	return color.RGBA{l(a.R, b.R), l(a.G, b.G), l(a.B, b.B), 255}
}

// render draws the scene at the requested size. Each width is drawn directly, without resizing: the
// result stays sharp at every size.
func (s scene) render(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fw, fh := float64(w), float64(h)
	horizon := 1.0
	if s.water {
		horizon = 0.62
	}
	for y := range h {
		fy := float64(y) / fh
		for x := range w {
			fx := float64(x) / fw
			sy := fy
			reflected := s.water && fy > horizon
			if reflected {
				sy = 2*horizon - fy // mirror above the horizon
			}
			c := mix(s.skyTop, s.skyBottom, math.Min(sy/horizon, 1))
			dx, dy := (fx-s.sunX)*fw/fh, sy-s.sunY
			if d := math.Hypot(dx, dy); d < s.sunR {
				c = s.sun
			} else if d < s.sunR*2.2 {
				c = mix(s.sun, c, (d-s.sunR)/(s.sunR*1.2))
			}
			for _, r := range s.ridges {
				top := r.base - r.amplitude*(0.6*math.Sin(fx*r.freq*2*math.Pi+r.phase)+0.4*math.Sin(fx*r.freq*5.3*math.Pi+r.phase*1.7))
				if sy > top {
					c = r.color
				}
			}
			if reflected {
				c = mix(c, color.RGBA{20, 40, 60, 255}, 0.35+0.04*math.Sin(fy*fh*0.9))
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

// encode produces a quality 80 JPEG, without any metadata (S-02).
func encode(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
