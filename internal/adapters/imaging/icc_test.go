package imaging

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image/png"
	"os"
	"strings"
	"testing"
	"unicode/utf16"

	"golang.org/x/image/tiff"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

var (
	adobeRGB   = [3][3]float64{{0.6097, 0.3111, 0.0195}, {0.2053, 0.6257, 0.0609}, {0.1492, 0.0632, 0.7446}}
	proPhoto   = [3][3]float64{{0.7977, 0.2880, 0.0}, {0.1352, 0.7119, 0.0}, {0.0313, 0.0001, 0.8249}}
	displayP3  = [3][3]float64{{0.5151, 0.2412, -0.0011}, {0.2920, 0.6922, 0.0419}, {0.1571, 0.0666, 0.7841}}
	srgbFromV4 = [3][3]float64{{0.4360, 0.2225, 0.0139}, {0.3851, 0.7169, 0.0971}, {0.1431, 0.0606, 0.7139}}
)

// buildICC builds a minimal ICC profile: header, description (v2 “desc” or v4 “mluc”) and, if prim
// is not nil, the rXYZ, gXYZ, bXYZ primaries.
func buildICC(space, desc string, v4 bool, prim *[3][3]float64) []byte {
	be := binary.BigEndian
	type tag struct {
		sig  string
		data []byte
	}
	var tags []tag
	if v4 {
		u := utf16.Encode([]rune(desc))
		d := append([]byte("mluc\x00\x00\x00\x00"), be.AppendUint32(be.AppendUint32(nil, 1), 12)...)
		d = append(d, "frFR"...)
		d = be.AppendUint32(be.AppendUint32(d, uint32(2*len(u))), 28)
		for _, c := range u {
			d = be.AppendUint16(d, c)
		}
		tags = append(tags, tag{"desc", d})
	} else {
		d := be.AppendUint32([]byte("desc\x00\x00\x00\x00"), uint32(len(desc)+1))
		tags = append(tags, tag{"desc", append(append(d, desc...), 0)})
	}
	if prim != nil {
		for i, sig := range []string{"rXYZ", "gXYZ", "bXYZ"} {
			d := []byte("XYZ \x00\x00\x00\x00")
			for j := range 3 {
				d = be.AppendUint32(d, uint32(int32(prim[i][j]*65536)))
			}
			tags = append(tags, tag{sig, d})
		}
	}
	head := make([]byte, 128)
	copy(head[16:], (space + "    ")[:4])
	copy(head[36:], "acsp")
	table := be.AppendUint32(nil, uint32(len(tags)))
	var body []byte
	off := 128 + 4 + 12*len(tags)
	for _, t := range tags {
		table = append(table, t.sig...)
		table = be.AppendUint32(be.AppendUint32(table, uint32(off+len(body))), uint32(len(t.data)))
		body = append(body, t.data...)
		for len(body)%4 != 0 {
			body = append(body, 0)
		}
	}
	out := append(append(head, table...), body...)
	be.PutUint32(out, uint32(len(out)))
	return out
}

// jpegWithICC inserts the profile into APP2 segments, split into chunks of chunk bytes.
func jpegWithICC(t *testing.T, icc []byte, chunk int) []byte {
	jpg := encodeJPEG(t, scene(600, 400))
	out := append([]byte{}, jpg[:2]...)
	var parts [][]byte
	for len(icc) > chunk {
		parts, icc = append(parts, icc[:chunk]), icc[chunk:]
	}
	parts = append(parts, icc)
	for i, p := range parts {
		out = append(out, segment(0xE2, append([]byte{'I', 'C', 'C', '_', 'P', 'R', 'O', 'F', 'I', 'L', 'E', 0, byte(i + 1), byte(len(parts))}, p...))...)
	}
	return append(out, jpg[2:]...)
}

// pngWithICC adds an iCCP block right after the IHDR header.
func pngWithICC(t *testing.T, icc []byte) []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, scene(300, 200)); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	_, _ = w.Write(icc)
	_ = w.Close()
	data := append([]byte("Profil\x00\x00"), z.Bytes()...)
	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	chunk = append(append(chunk, "iCCP"...), data...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:]))
	ihdrEnd := 8 + 12 + 13
	return append(append(append([]byte{}, b[:ihdrEnd]...), chunk...), b[ihdrEnd:]...)
}

// tiffWithICC adds tag 34675 to the first IFD of a TIFF written by x/image.
func tiffWithICC(t *testing.T, icc []byte) []byte {
	var buf bytes.Buffer
	if err := tiff.Encode(&buf, scene(300, 200), nil); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	le := binary.LittleEndian
	ifd := int(le.Uint32(b[4:]))
	n := int(le.Uint16(b[ifd:]))
	// New IFD at the end of the file: old entries + the profile (tags stay sorted).
	iccOff := len(b)
	out := append(append([]byte{}, b...), icc...)
	newIFD := len(out)
	out = le.AppendUint16(out, uint16(n+1))
	out = append(out, b[ifd+2:ifd+2+12*n]...)
	out = le.AppendUint16(out, 34675)
	out = le.AppendUint16(out, 7)
	out = le.AppendUint32(out, uint32(len(icc)))
	out = le.AppendUint32(out, uint32(iccOff))
	out = le.AppendUint32(out, 0)
	le.PutUint32(out[4:], uint32(newIFD))
	return out
}

// F-22: a source outside sRGB is refused with a clear message, an sRGB source goes through.
func TestColorProfiles(t *testing.T) {
	lcms, err := os.ReadFile("testdata/srgb-lcms.icc")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		icc    []byte
		accept bool
		want   string
	}{
		{"lcms sRGB", lcms, true, ""},
		{"named sRGB v2", buildICC("RGB", "sRGB IEC61966-2.1", false, &srgbPrimaries), true, ""},
		{"sRGB v4 with a silent name", buildICC("RGB", "c2", true, &srgbFromV4), true, ""},
		{"sRGB without primaries", buildICC("RGB", "sRGB built-in", false, nil), true, ""},
		{"grayscale", buildICC("GRAY", "Gray Gamma 2.2", false, nil), true, ""},
		{"Adobe RGB", buildICC("RGB", "Adobe RGB (1998)", false, &adobeRGB), false, "Adobe RGB (1998)"},
		{"ProPhoto v4", buildICC("RGB", "ProPhoto RGB", true, &proPhoto), false, "ProPhoto RGB"},
		{"Display P3", buildICC("RGB", "Display P3", true, &displayP3), false, "Display P3"},
		{"fake sRGB name", buildICC("RGB", "sRGB (extended)", false, &adobeRGB), false, "sRGB (extended)"},
		{"unknown RGB without primaries", buildICC("RGB", "My screen", false, nil), false, "My screen"},
		{"CMYK", buildICC("CMYK", "Coated FOGRA39", false, nil), false, "Coated FOGRA39"},
	}
	for _, c := range cases {
		for format, src := range map[string][]byte{
			"JPEG": jpegWithICC(t, c.icc, 200), "PNG": pngWithICC(t, c.icc), "TIFF": tiffWithICC(t, c.icc),
		} {
			_, err := Processor{}.Process(src, app.ProcessOptions{Widths: domain.WebWidths, Watermark: watermark, Print: true})
			switch {
			case c.accept && err != nil:
				t.Errorf("%s (%s) refused: %v", c.name, format, err)
			case !c.accept && !errors.Is(err, app.ErrColorProfile):
				t.Errorf("%s (%s): %v, want ErrColorProfile", c.name, format, err)
			case !c.accept && (!strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "sRGB")):
				t.Errorf("%s (%s): unclear message: %v", c.name, format, err)
			}
		}
	}
}

// A damaged or incomplete profile does not block a readable image: it is treated as sRGB.
func TestBrokenProfileIsIgnored(t *testing.T) {
	adobe := buildICC("RGB", "Adobe RGB (1998)", false, &adobeRGB)
	for name, src := range map[string][]byte{
		"truncated profile": jpegWithICC(t, adobe[:60], 200),
		"missing chunk": func() []byte {
			b := jpegWithICC(t, adobe, 100)
			return bytes.Replace(b, []byte("ICC_PROFILE\x00\x02"), []byte("ICC_PROFILE\x00\x09"), 1)
		}(),
	} {
		if _, err := (Processor{}).Process(src, app.ProcessOptions{Widths: []int{480}}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func FuzzColorProfile(f *testing.F) {
	f.Add(buildICC("RGB", "Adobe RGB (1998)", false, &adobeRGB))
	f.Add(buildICC("RGB", "c2", true, &srgbFromV4))
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = parseICC(b)
		_, _ = extractICC(b)
	})
}
