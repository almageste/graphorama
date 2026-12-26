package domain

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"slices"
	"testing"
)

// encodeJPEG produces a plain JPEG of w × h px, without metadata (standard encoder).
func encodeJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, w, h)), &jpeg.Options{Quality: 50}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// withSegment inserts a segment (marker 0xFF m) right after SOI.
func withSegment(b []byte, m byte, payload []byte) []byte {
	n := len(payload) + 2
	seg := append([]byte{0xFF, m, byte(n >> 8), byte(n)}, payload...)
	return slices.Concat(b[:2], seg, b[2:])
}

func TestParseJPEG(t *testing.T) {
	plain := encodeJPEG(t, 640, 427)
	exif := withSegment(plain, 0xE1, append([]byte("Exif\x00\x00"), make([]byte, 100)...))
	big := withSegment(plain, 0xE1, make([]byte, 0xFFFF-2))

	h, err := ParseJPEG(plain)
	if err != nil || h.Width != 640 || h.Height != 427 || len(h.Metadata) != 0 {
		t.Fatalf("plain JPEG: %+v, %v", h, err)
	}
	// Between two scans of a progressive image, and after a restart marker, the reading goes on.
	eoi := len(plain) - 2
	scan := []byte{0xFF, 0xDA, 0, 3, 1, 0x12, 0xFF, 0x00, 0xFF, 0xD0, 0x34}
	if h, err := ParseJPEG(slices.Concat(plain[:eoi], scan, plain[eoi:])); err != nil || len(h.Metadata) != 0 {
		t.Errorf("two scans: %+v, %v", h, err)
	}
	if h, err := ParseJPEG(withSegment(plain, 0xE0, []byte("JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00"))); err != nil || len(h.Metadata) != 0 {
		t.Errorf("APP0 (JFIF) is not metadata: %+v, %v", h, err)
	}
	for name, c := range map[string]struct {
		b    []byte
		want []string
	}{
		"EXIF":                 {exif, []string{"APP1"}},
		"XMP and ICC":          {withSegment(withSegment(plain, 0xE2, []byte("ICC_PROFILE\x00")), 0xE1, []byte("http://ns.adobe.com/xap/1.0/\x00")), []string{"APP1", "APP2"}},
		"IPTC":                 {withSegment(plain, 0xED, []byte("Photoshop 3.0\x00")), []string{"APP13"}},
		"comment":              {withSegment(plain, 0xFE, []byte("Alex")), []string{"COM"}},
		"after the image data": {slices.Concat(plain[:eoi], []byte{0xFF, 0xE1, 0, 6, 'E', 'x', 'i', 'f'}, plain[eoi:]), []string{"APP1"}},
	} {
		if h, err := ParseJPEG(c.b); err != nil || !slices.Equal(h.Metadata, c.want) {
			t.Errorf("%s: %+v, %v", name, h, err)
		}
	}
	for name, b := range map[string][]byte{
		"empty":                nil,
		"not a JPEG":           []byte("<html><script>alert(1)</script></html>"),
		"PNG":                  []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR"),
		"truncated header":     plain[:20],
		"truncated segment":    big[:1024],
		"truncated image":      plain[:len(plain)/2],
		"without its end":      plain[:eoi],
		"data after the image": slices.Concat(plain, []byte("GPS 45.9,6.1")),
		"second image":         slices.Concat(plain, exif),
		"end before the image": {0xFF, 0xD8, 0xFF, 0xD9},
	} {
		if _, err := ParseJPEG(b); !errors.Is(err, ErrNotJPEG) {
			t.Errorf("%s: error %v, want ErrNotJPEG", name, err)
		}
	}
}

func TestCheckWebFile(t *testing.T) {
	p := validPhoto() // 3000 × 2000
	small := Photo{Width: 900, Height: 600}
	cases := []struct {
		name  string
		photo Photo
		w     int
		file  []byte
		ok    bool
	}{
		{"exact size", p, 1200, encodeJPEG(t, 1200, 800), true},
		{"one pixel of rounding", p, 2000, encodeJPEG(t, 2000, 1334), true},
		{"smaller than expected", p, 480, encodeJPEG(t, 400, 266), true},
		{"narrow photo, copy at its own width", small, 2000, encodeJPEG(t, 900, 600), true},
		{"original in the 2000 size", p, 2000, encodeJPEG(t, 3000, 2000), false},
		{"narrow photo, file wider than the original", small, 2000, encodeJPEG(t, 2000, 1333), false},
		{"wrong proportions", p, 1200, encodeJPEG(t, 1200, 1200), false},
		{"metadata", p, 480, withSegment(encodeJPEG(t, 480, 320), 0xE1, []byte("Exif\x00\x00")), false},
		{"heavier than any web file", p, 480, slices.Concat(encodeJPEG(t, 480, 320), make([]byte, MaxWebFileBytes)), false},
		{"not an image", p, 480, []byte("<script>alert(1)</script>"), false},
	}
	for _, c := range cases {
		err := c.photo.CheckWebFile(c.w, c.file)
		if c.ok && err != nil {
			t.Errorf("%s: wrongly refused: %v", c.name, err)
		}
		if !c.ok && !errors.Is(err, ErrInvalidWebFile) {
			t.Errorf("%s: accepted (%v), want ErrInvalidWebFile", c.name, err)
		}
	}
}
