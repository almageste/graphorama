// Package imaging produces the files of a photo in pure Go (F-22): three watermarked web sizes, a
// full-resolution print file and a copy for the AI (F-27). All are re-encoded as JPEG: no metadata
// of the source (EXIF, GPS, XMP, ICC profile) survives (S-02). The files produced are therefore
// read as sRGB: a source with another color profile is refused (app.ErrColorProfile), see icc.go.
package imaging

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png" // PNG decoder (PNG sources and watermark)
	"slices"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/tiff" // TIFF decoder (8 or 16-bit darktable exports)

	"github.com/almageste/graphorama/internal/app"
)

// JPEG qualities: web ~80 (F-22), high for print, medium for the AI copy (only the content
// matters).
const (
	WebQuality   = 80
	PrintQuality = 92
	AIQuality    = 85
	// The web files are made again from the copy without a watermark (F-93): it is hardly compressed.
	CleanQuality = 94
)

// MaxPixels refuses an oversized source (decompression bomb): 200 megapixels.
const MaxPixels = 200_000_000

// Processor implements app.ImageProcessor.
type Processor struct{}

var _ app.ImageProcessor = Processor{}

func (Processor) Process(source []byte, opts app.ProcessOptions) (app.Renditions, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(source))
	if err != nil {
		return app.Renditions{}, fmt.Errorf("%w: %w", app.ErrUnsupportedImage, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > MaxPixels {
		return app.Renditions{}, fmt.Errorf("image of %d × %d pixels refused (maximum %d megapixels)", cfg.Width, cfg.Height, MaxPixels/1_000_000)
	}
	if err := checkColorProfile(source); err != nil {
		return app.Renditions{}, err
	}
	decoded, _, err := image.Decode(bytes.NewReader(source))
	if err != nil {
		return app.Renditions{}, fmt.Errorf("%w: %w", app.ErrUnsupportedImage, err)
	}
	img := orient(toRGBA(decoded), opts.Orientation)
	b := img.Bounds()
	out := app.Renditions{Width: b.Dx(), Height: b.Dy(), Web: map[int][]byte{}}

	var mark *image.NRGBA
	if len(opts.WatermarkPNG) > 0 {
		if mark, err = decodeMark(opts.WatermarkPNG); err != nil {
			return app.Renditions{}, err
		}
	}
	// From the largest to the smallest: each size is reduced from the previous one, faster than
	// from the source and without visible loss.
	widths := slices.Clone(opts.Widths)
	slices.Sort(widths)
	slices.Reverse(widths)
	prev := img
	for i, w := range widths {
		resized := resize(prev, min(w, b.Dx()))
		prev = resized
		if opts.Clean && i == 0 {
			if out.Clean, err = encode(resized, CleanQuality); err != nil {
				return app.Renditions{}, err
			}
		}
		web := image.NewRGBA(resized.Bounds())
		draw.Draw(web, web.Bounds(), resized, image.Point{}, draw.Src)
		if mark != nil {
			stampImage(web, mark, opts.Watermark)
		} else {
			stampText(web, opts.Watermark)
		}
		if out.Web[w], err = encode(web, WebQuality); err != nil {
			return app.Renditions{}, err
		}
	}
	if opts.AIWidth > 0 {
		if out.AICopy, err = encode(resize(img, min(opts.AIWidth, b.Dx())), AIQuality); err != nil {
			return app.Renditions{}, err
		}
	}
	if opts.Print {
		if out.Print, err = encode(img, PrintQuality); err != nil {
			return app.Renditions{}, err
		}
	}
	return out, nil
}

func encode(img image.Image, quality int) ([]byte, error) {
	var buf bytes.Buffer
	// The encoder of the standard library writes no metadata segment.
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// toRGBA converts to 8-bit RGBA (16-bit TIFFs are brought down to 8 bits), opaque.
func toRGBA(src image.Image) *image.RGBA {
	if rgba, ok := src.(*image.RGBA); ok && rgba.Bounds().Min == (image.Point{}) {
		return rgba
	}
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	// White background under any transparency (PNG), then the image on top.
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Over)
	return dst
}

// resize reduces the image to width w, keeping proportions (Catmull-Rom).
func resize(src *image.RGBA, w int) *image.RGBA {
	b := src.Bounds()
	if w >= b.Dx() {
		return src
	}
	h := max(1, (b.Dy()*w+b.Dx()/2)/b.Dx())
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, b, xdraw.Src, nil)
	return dst
}

// orient applies the EXIF orientation to the pixels (1 to 8, TIFF standard).
func orient(src *image.RGBA, o int) *image.RGBA {
	if o <= 1 || o > 8 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	swap := o >= 5
	dw, dh := w, h
	if swap {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range h {
		for x := range w {
			var dx, dy int
			switch o {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			si := src.PixOffset(x, y)
			di := dst.PixOffset(dx, dy)
			copy(dst.Pix[di:di+4], src.Pix[si:si+4])
		}
	}
	return dst
}
