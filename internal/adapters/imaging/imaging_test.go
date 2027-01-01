package imaging

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"testing"

	"golang.org/x/image/tiff"

	"github.com/almageste/graphorama/internal/adapters/exif"
	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// scene draws a test image: a gradient, with a red mark in the top left corner to check the
// orientation.
func scene(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(40 + 100*x/w), uint8(60 + 120*y/h), 140, 255})
		}
	}
	for y := range h / 10 {
		for x := range w / 10 {
			img.Set(x, y, color.RGBA{230, 20, 20, 255})
		}
	}
	return img
}

func encodeJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// segment builds a JPEG segment (marker + size + content).
func segment(marker byte, payload []byte) []byte {
	return append([]byte{0xFF, marker, byte((len(payload) + 2) >> 8), byte(len(payload) + 2)}, payload...)
}

// exifWithGPS is an EXIF block (Intel): orientation 6, a GPS IFD with a latitude.
func exifWithGPS() []byte {
	le := binary.LittleEndian
	b := []byte("Exif\x00\x00II*\x00\x08\x00\x00\x00")
	// IFD0: 2 entries (orientation, GPS pointer)
	b = le.AppendUint16(b, 2)
	b = append(b, le.AppendUint16(le.AppendUint16(nil, 0x0112), 3)...)
	b = le.AppendUint32(b, 1)
	b = append(b, 6, 0, 0, 0)
	b = append(b, le.AppendUint16(le.AppendUint16(nil, 0x8825), 4)...)
	b = le.AppendUint32(b, 1)
	b = le.AppendUint32(b, 8+2+24+4)
	b = le.AppendUint32(b, 0)
	// GPS IFD: GPSLatitudeRef “N”, then the text “GPS 45.9N 6.8E” to find it again.
	b = le.AppendUint16(b, 1)
	b = append(b, le.AppendUint16(le.AppendUint16(nil, 0x0001), 2)...)
	b = le.AppendUint32(b, 2)
	b = append(b, 'N', 0, 0, 0)
	b = le.AppendUint32(b, 0)
	return append(b, []byte("GPS 45.9N 6.8E")...)
}

// sourceWithMetadata inserts EXIF (with GPS), XMP, ICC and a comment into a JPEG.
func sourceWithMetadata(t *testing.T, img image.Image) []byte {
	t.Helper()
	jpg := encodeJPEG(t, img)
	var out []byte
	out = append(out, jpg[:2]...)
	out = append(out, segment(0xE1, exifWithGPS())...)
	out = append(out, segment(0xE1, []byte("http://ns.adobe.com/xap/1.0/\x00<x:xmpmeta>darktable</x:xmpmeta>"))...)
	out = append(out, segment(0xE2, []byte("ICC_PROFILE\x00\x01\x01sRGB"))...)
	out = append(out, segment(0xFE, []byte("Alex, Annecy"))...)
	return append(out, jpg[2:]...)
}

var watermark = domain.Watermark{Text: "© Alex", Position: domain.WatermarkBottomRight, Opacity: 0.6}

func process(t *testing.T, src []byte, opts app.ProcessOptions) app.Renditions {
	t.Helper()
	r, err := Processor{}.Process(src, opts)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// F-22, S-02: a test checks that web files have no EXIF nor GPS. Do not disable it.
func TestOutputsHaveNoMetadata(t *testing.T) {
	src := sourceWithMetadata(t, scene(3000, 2000))
	if segs, _ := MetadataSegments(src); len(segs) != 4 {
		t.Fatalf("the test source should have 4 metadata segments: %v", segs)
	}
	if md, _ := (exif.Reader{}).Read(src); !md.HasGPS || md.Orientation != 6 {
		t.Fatalf("the test source should have GPS and an orientation: %+v", md)
	}
	r := process(t, src, app.ProcessOptions{Widths: domain.WebWidths, Watermark: watermark, Print: true, AIWidth: 1200, Clean: true})
	files := map[string][]byte{"print": r.Print, "AI copy": r.AICopy, "clean copy": r.Clean}
	for w, b := range r.Web {
		files["web "+string(rune('0'+w/1000))+"xxx"] = b
	}
	if len(files) != 6 {
		t.Fatalf("%d files produced", len(files))
	}
	for name, b := range files {
		segs, err := MetadataSegments(b)
		if err != nil || len(segs) > 0 {
			t.Errorf("%s: metadata segments %v (%v)", name, segs, err)
		}
		md, err := exif.Reader{}.Read(b)
		if err != nil || md.HasGPS || md.Orientation != 0 || md.Technical != (domain.TechnicalData{}) {
			t.Errorf("%s: EXIF read back %+v (%v)", name, md, err)
		}
		for _, leak := range []string{"Exif", "GPS", "xmpmeta", "ICC_PROFILE", "Annecy"} {
			if bytes.Contains(b, []byte(leak)) {
				t.Errorf("%s: contains %q", name, leak)
			}
		}
	}
}

func TestSizesAndOrientation(t *testing.T) {
	// Source of 3000 × 2000 with orientation 6 (90° clockwise rotation): portrait of 2000 × 3000.
	r := process(t, encodeJPEG(t, scene(3000, 2000)), app.ProcessOptions{Widths: domain.WebWidths, Orientation: 6, Watermark: watermark})
	if r.Width != 2000 || r.Height != 3000 || r.Print != nil || r.AICopy != nil {
		t.Fatalf("dimensions %d × %d, impression %v", r.Width, r.Height, r.Print != nil)
	}
	photo := domain.Photo{Width: r.Width, Height: r.Height}
	for _, w := range domain.WebWidths {
		img, err := jpeg.Decode(bytes.NewReader(r.Web[w]))
		if err != nil {
			t.Fatal(err)
		}
		if b := img.Bounds(); b.Dx() != w || b.Dy() != photo.HeightFor(w) {
			t.Errorf("width %d: %d × %d, want %d × %d", w, b.Dx(), b.Dy(), w, photo.HeightFor(w))
		}
	}
	// The red mark of the source's top left corner is now at the top right.
	img, _ := jpeg.Decode(bytes.NewReader(r.Web[480]))
	if c := color.RGBAModel.Convert(img.At(470, 10)).(color.RGBA); c.R < 180 || c.G > 80 {
		t.Errorf("orientation not applied: %+v at the top right", c)
	}

	// A source narrower than the largest size is never enlarged.
	small := process(t, encodeJPEG(t, scene(900, 600)), app.ProcessOptions{Widths: []int{480, 1200}, Watermark: watermark})
	img, _ = jpeg.Decode(bytes.NewReader(small.Web[1200]))
	if img.Bounds().Dx() != 900 {
		t.Errorf("900 px source enlarged to %d", img.Bounds().Dx())
	}
}

// diff returns the share (in %) of the pixels of r whose luminance differs by more than 24.
func diff(a, b image.Image, r image.Rectangle) float64 {
	changed := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			ca, cb := color.GrayModel.Convert(a.At(x, y)).(color.Gray), color.GrayModel.Convert(b.At(x, y)).(color.Gray)
			if math.Abs(float64(ca.Y)-float64(cb.Y)) > 24 {
				changed++
			}
		}
	}
	return 100 * float64(changed) / float64(r.Dx()*r.Dy())
}

// F-34: size of the watermark, and repetition over the whole image so that no crop removes it.
func TestWatermarkSizeAndRepetition(t *testing.T) {
	src := encodeJPEG(t, scene(2400, 1600))
	logo := image.NewNRGBA(image.Rect(0, 0, 40, 20))
	for i := range logo.Pix {
		logo.Pix[i] = 255
	}
	var mark bytes.Buffer
	if err := png.Encode(&mark, logo); err != nil {
		t.Fatal(err)
	}
	render := func(w domain.Watermark, png []byte) image.Image {
		r := process(t, src, app.ProcessOptions{Widths: []int{1200}, Watermark: w, WatermarkPNG: png})
		img, err := jpeg.Decode(bytes.NewReader(r.Web[1200]))
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	plain := render(domain.Watermark{}, nil)
	for name, png := range map[string][]byte{"text": nil, "logo": mark.Bytes()} {
		at := func(pos domain.WatermarkPosition, size float64) image.Image {
			return render(domain.Watermark{Text: "© Alex", Position: pos, Opacity: 0.6, Size: size}, png)
		}
		if d := diff(at(domain.WatermarkBottomRight, 0), at(domain.WatermarkBottomRight, 1), plain.Bounds()); d > 0 {
			t.Errorf("%s: size 1 is not the normal size (%.2f %%)", name, d)
		}
		small, large := diff(plain, at(domain.WatermarkCenter, 1), plain.Bounds()), diff(plain, at(domain.WatermarkCenter, 3), plain.Bounds())
		if large < 4*small {
			t.Errorf("%s: size 3 changes %.2f %% of the pixels, size 1 %.2f %%", name, large, small)
		}
		// Any crop of a third of the width and of the height keeps a part of the watermark.
		repeated := at(domain.WatermarkRepeated, 1)
		for y := 0; y+266 <= 800; y += 89 {
			for x := 0; x+400 <= 1200; x += 100 {
				if d := diff(plain, repeated, image.Rect(x, y, x+400, y+266)); d < 0.5 {
					t.Errorf("%s: crop at %d,%d without a watermark (%.2f %%)", name, x, y, d)
				}
			}
		}
	}
	// A long text at the largest size is reduced: both edges stay untouched.
	long := render(domain.Watermark{Text: "© Alex Martin · Photographs of the mountains", Position: domain.WatermarkCenter, Opacity: 0.6, Size: 5}, nil)
	for _, edge := range []image.Rectangle{image.Rect(0, 0, 8, 800), image.Rect(1192, 0, 1200, 800)} {
		if d := diff(plain, long, edge); d > 0 {
			t.Errorf("long text cut at %v (%.2f %%)", edge, d)
		}
	}
}

func TestWatermarkIsVisible(t *testing.T) {
	src := encodeJPEG(t, scene(2400, 1600))
	plain := process(t, src, app.ProcessOptions{Widths: []int{1200}})
	marked := process(t, src, app.ProcessOptions{Widths: []int{1200}, Watermark: watermark})
	a, _ := jpeg.Decode(bytes.NewReader(plain.Web[1200]))
	b, _ := jpeg.Decode(bytes.NewReader(marked.Web[1200]))
	corner := image.Rect(1080, 740, 1190, 790) // bottom right: the watermark
	opposite := image.Rect(0, 0, 300, 80)      // top left: untouched
	if d := diff(a, b, corner); d < 3 {
		t.Errorf("watermark invisible in the corner (%.1f %% of the pixels changed)", d)
	}
	if d := diff(a, b, opposite); d > 0 {
		t.Errorf("the rest of the image is changed (%.1f %%)", d)
	}
	// The print file and the AI copy never carry the watermark (F-22, F-27).
	both := process(t, src, app.ProcessOptions{Widths: []int{1200}, Watermark: watermark, Print: true, AIWidth: 1200})
	ai, _ := jpeg.Decode(bytes.NewReader(both.AICopy))
	if d := diff(a, ai, corner); d > 0 {
		t.Errorf("the AI copy carries the watermark (%.1f %%)", d)
	}
	// Nor does the private copy, at the largest web size: the same watermark put on it later gives the
	// same image as at the first upload, give or take the compression (F-93).
	clean := process(t, src, app.ProcessOptions{Widths: []int{480, 1200}, Watermark: watermark, Clean: true}).Clean
	kept, _ := jpeg.Decode(bytes.NewReader(clean))
	if d := diff(a, kept, corner); d > 0 || kept.Bounds().Dx() != 1200 {
		t.Errorf("clean copy of %d px, %.1f %% of the corner changed", kept.Bounds().Dx(), d)
	}
	again, _ := jpeg.Decode(bytes.NewReader(process(t, clean, app.ProcessOptions{Widths: []int{480, 1200}, Watermark: watermark}).Web[1200]))
	if d := diff(b, again, again.Bounds()); d > 0.5 {
		t.Errorf("made again from the clean copy: %.1f %% of the pixels differ", d)
	}
	pr, _ := jpeg.Decode(bytes.NewReader(both.Print))
	if pr.Bounds().Dx() != 2400 {
		t.Errorf("print file of %d px instead of full resolution", pr.Bounds().Dx())
	}

	// Image watermark (PNG logo) at the top left.
	logo := image.NewNRGBA(image.Rect(0, 0, 200, 100))
	for i := range logo.Pix {
		logo.Pix[i] = 255
	}
	var png_ bytes.Buffer
	_ = png.Encode(&png_, logo)
	withLogo := process(t, src, app.ProcessOptions{Widths: []int{1200}, WatermarkPNG: png_.Bytes(),
		Watermark: domain.Watermark{Position: domain.WatermarkTopLeft, Opacity: 0.8}})
	c, _ := jpeg.Decode(bytes.NewReader(withLogo.Web[1200]))
	if d := diff(a, c, image.Rect(30, 30, 200, 80)); d < 50 {
		t.Errorf("logo invisible (%.1f %%)", d)
	}
}

func TestTIFF16Bits(t *testing.T) {
	src := image.NewRGBA64(image.Rect(0, 0, 1600, 1000))
	for i := range src.Pix {
		src.Pix[i] = byte(i * 7)
	}
	var buf bytes.Buffer
	if err := tiff.Encode(&buf, src, nil); err != nil {
		t.Fatal(err)
	}
	r := process(t, buf.Bytes(), app.ProcessOptions{Widths: domain.WebWidths, Watermark: watermark, Print: true})
	if r.Width != 1600 || len(r.Web) != 3 || len(r.Print) == 0 {
		t.Errorf("TIFF: %d × %d, %d sizes", r.Width, r.Height, len(r.Web))
	}
}

func TestRejects(t *testing.T) {
	for name, src := range map[string][]byte{"empty": nil, "text": []byte("bonjour"), "truncated JPEG": encodeJPEG(t, scene(100, 100))[:200]} {
		if _, err := (Processor{}).Process(src, app.ProcessOptions{Widths: []int{480}}); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

// Order of magnitude for J2 (“push in under 30 s”): a 24-megapixel source.
func BenchmarkProcess24MP(b *testing.B) {
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, scene(6000, 4000), &jpeg.Options{Quality: 92})
	opts := app.ProcessOptions{Widths: domain.WebWidths, Watermark: watermark, Print: true, AIWidth: 1200}
	for b.Loop() {
		if _, err := (Processor{}).Process(buf.Bytes(), opts); err != nil {
			b.Fatal(err)
		}
	}
}
