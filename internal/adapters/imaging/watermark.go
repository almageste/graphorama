package imaging

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"sync"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/opentype"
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

// stampText embeds the text of the watermark: translucent white over a light shadow, at a size
// proportional to the width of the image (readable from 480 to 2000 px).
func stampText(img *image.RGBA, wm domain.Watermark) {
	if wm.Text == "" {
		return
	}
	f, err := watermarkFont()
	if err != nil {
		return
	}
	b := img.Bounds()
	size := max(11, float64(b.Dx())*0.022)
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return
	}
	defer face.Close()
	adv := font.MeasureString(face, wm.Text).Ceil()
	m := face.Metrics()
	h := (m.Ascent + m.Descent).Ceil()
	margin := max(6, b.Dx()/60)
	at := placement(b, adv, h, margin, wm.Position)
	alpha := uint8(255 * wm.Opacity)
	dot := fixed.P(at.X, at.Y+m.Ascent.Ceil())
	shadow := max(1, int(size/18))
	for _, layer := range []struct {
		c      color.NRGBA
		offset int
	}{{color.NRGBA{0, 0, 0, alpha / 2}, shadow}, {color.NRGBA{255, 255, 255, alpha}, 0}} {
		d := font.Drawer{Dst: img, Src: image.NewUniform(layer.c), Face: face,
			Dot: dot.Add(fixed.P(layer.offset, layer.offset))}
		d.DrawString(wm.Text)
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

// stampImage embeds a logo: 18% of the image width, at the chosen opacity.
func stampImage(img *image.RGBA, mark *image.NRGBA, wm domain.Watermark) {
	b, mb := img.Bounds(), mark.Bounds()
	w := max(1, b.Dx()*18/100)
	h := max(1, mb.Dy()*w/mb.Dx())
	scaled := image.NewNRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(scaled, scaled.Bounds(), mark, mb, xdraw.Src, nil)
	at := placement(b, w, h, max(6, b.Dx()/60), wm.Position)
	mask := image.NewUniform(color.Alpha{uint8(255 * wm.Opacity)})
	draw.DrawMask(img, image.Rectangle{Min: at, Max: at.Add(image.Pt(w, h))}, scaled, image.Point{}, mask, image.Point{}, draw.Over)
}
