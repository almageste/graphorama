package imaging

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"sync"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/f64"
	"golang.org/x/image/math/fixed"

	"github.com/almageste/graphorama/internal/domain"
)

// The Go Medium font (BSD license, provided by golang.org/x/image) is embedded: the watermark
// depends on no installed font.
var (
	fontOnce sync.Once
	goFont   *opentype.Font
	fontErr  error
)

func watermarkFont() (*opentype.Font, error) {
	fontOnce.Do(func() { goFont, fontErr = opentype.Parse(gomedium.TTF) })
	return goFont, fontErr
}

// placement returns the top left corner of a w × h block for the chosen position.
func placement(bounds image.Rectangle, w, h, margin int, pos domain.WatermarkPosition) image.Point {
	left, top := bounds.Min.X+margin, bounds.Min.Y+margin
	right, bottom := bounds.Max.X-margin-w, bounds.Max.Y-margin-h
	switch pos {
	case domain.WatermarkTopLeft:
		return image.Pt(left, top)
	case domain.WatermarkTopRight:
		return image.Pt(right, top)
	case domain.WatermarkBottomLeft:
		return image.Pt(left, bottom)
	case domain.WatermarkCenter:
		return image.Pt(bounds.Min.X+(bounds.Dx()-w)/2, bounds.Min.Y+(bounds.Dy()-h)/2)
	}
	return image.Pt(right, bottom)
}

// sizeFactor is the size chosen for the watermark; 1 when it is not set.
func sizeFactor(wm domain.Watermark) float64 {
	if wm.Size == 0 {
		return domain.DefaultWatermarkSize
	}
	return wm.Size
}

// edgeMargin is the distance between the watermark and the edges of the image.
func edgeMargin(b image.Rectangle) int { return max(6, b.Dx()/60) }

// stampText embeds the text of the watermark: translucent white over a light shadow, at a size
// proportional to the width of the image (readable from 480 to 2000 px). A text wider than the
// image is reduced until it fits. themes/default/static/images.js draws the same watermark.
func stampText(img *image.RGBA, wm domain.Watermark) {
	if wm.Text == "" {
		return
	}
	f, err := watermarkFont()
	if err != nil {
		return
	}
	b := img.Bounds()
	margin := edgeMargin(b)
	size := max(11, float64(b.Dx())*0.022*sizeFactor(wm))
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return
	}
	defer func() { face.Close() }()
	adv := font.MeasureString(face, wm.Text).Ceil()
	if room := b.Dx() - 2*margin; adv > room && room > 0 {
		size *= float64(room) / float64(adv)
		smaller, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
		if err != nil {
			return
		}
		face.Close()
		face = smaller
		adv = font.MeasureString(face, wm.Text).Ceil()
	}
	m := face.Metrics()
	h := (m.Ascent + m.Descent).Ceil()
	alpha := uint8(255 * wm.Opacity)
	shadow := max(1, int(size/18))
	write := func(dst draw.Image, at image.Point) {
		dot := fixed.P(at.X, at.Y+m.Ascent.Ceil())
		for _, layer := range []struct {
			c      color.NRGBA
			offset int
		}{{color.NRGBA{0, 0, 0, alpha / 2}, shadow}, {color.NRGBA{255, 255, 255, alpha}, 0}} {
			d := font.Drawer{Dst: dst, Src: image.NewUniform(layer.c), Face: face,
				Dot: dot.Add(fixed.P(layer.offset, layer.offset))}
			d.DrawString(wm.Text)
		}
	}
	if wm.Position == domain.WatermarkRepeated {
		mark := image.NewRGBA(image.Rect(0, 0, adv+shadow, h+shadow))
		write(mark, image.Point{})
		repeat(img, mark, adv, h, sizeFactor(wm))
		return
	}
	write(img, placement(b, adv, h, margin, wm.Position))
}

// Repeated watermark: slanted lines, every other one shifted by half a step. The gap between two
// marks is a share of the image width, multiplied by the size of the watermark.
const (
	repeatAngle = -math.Pi / 6
	repeatGap   = 0.08
)

// repeat covers img with mark, whose visible part measures w × h.
func repeat(img *image.RGBA, mark image.Image, w, h int, size float64) {
	b := img.Bounds()
	gap := float64(b.Dx()) * repeatGap * size
	stepX, stepY := float64(w)+gap, float64(h)+gap
	sin, cos := math.Sincos(repeatAngle)
	cx, cy := float64(b.Min.X)+float64(b.Dx())/2, float64(b.Min.Y)+float64(b.Dy())/2
	reach := math.Hypot(float64(b.Dx()), float64(b.Dy())) / 2
	rows, cols := int(reach/stepY)+1, int(reach/stepX)+2
	for row := -rows; row <= rows; row++ {
		for col := -cols; col <= cols; col++ {
			// Top left corner of this mark, in the slanted frame centered on the image.
			x, y := float64(col)*stepX-float64(w)/2, float64(row)*stepY-float64(h)/2
			if row%2 != 0 {
				x += stepX / 2
			}
			at := f64.Aff3{cos, -sin, cx + x*cos - y*sin, sin, cos, cy + x*sin + y*cos}
			xdraw.BiLinear.Transform(img, at, mark, mark.Bounds(), xdraw.Over, nil)
		}
	}
}

func decodeMark(data []byte) (*image.NRGBA, error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("PNG watermark: %w", err)
	}
	b := src.Bounds()
	if b.Dx()*b.Dy() > 4_000_000 {
		return nil, fmt.Errorf("PNG watermark too large (%d × %d)", b.Dx(), b.Dy())
	}
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), src, b.Min, draw.Src)
	return out, nil
}

// stampImage embeds a logo: 18% of the image width at the normal size, at the chosen opacity. It
// never exceeds the image.
func stampImage(img *image.RGBA, mark *image.NRGBA, wm domain.Watermark) {
	b, mb := img.Bounds(), mark.Bounds()
	margin := edgeMargin(b)
	w := max(1, int(float64(b.Dx()*18)*sizeFactor(wm)/100))
	h := max(1, mb.Dy()*w/mb.Dx())
	if room := b.Dy() - 2*margin; h > room && room > 0 {
		w, h = max(1, mb.Dx()*room/mb.Dy()), room
	}
	scaled := image.NewNRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(scaled, scaled.Bounds(), mark, mb, xdraw.Src, nil)
	mask := image.NewUniform(color.Alpha{uint8(255 * wm.Opacity)})
	if wm.Position == domain.WatermarkRepeated {
		faded := image.NewRGBA(scaled.Bounds())
		draw.DrawMask(faded, faded.Bounds(), scaled, image.Point{}, mask, image.Point{}, draw.Src)
		repeat(img, faded, w, h, sizeFactor(wm))
		return
	}
	at := placement(b, w, h, margin, wm.Position)
	draw.DrawMask(img, image.Rectangle{Min: at, Max: at.Add(image.Pt(w, h))}, scaled, image.Point{}, mask, image.Point{}, draw.Over)
}
