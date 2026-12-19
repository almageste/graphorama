package imaging

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"unicode/utf16"

	"github.com/almageste/graphorama/internal/app"
)

// The files produced carry no ICC profile (S-02): they are read as sRGB. A source in another space
// (Adobe RGB, ProPhoto, Display P3, CMYK…) would give wrong colors, on the site as well as at the
// lab (F-22). For want of conversion, such a source is refused.

// colorProfile describes the ICC profile of a source.
type colorProfile struct {
	Space       string // “RGB”, “GRAY”, “CMYK”…
	Description string
	SRGB        bool
}

// checkColorProfile refuses a source whose ICC profile is not sRGB. Without a profile, the source
// is assumed to be sRGB, as browsers do. Grayscale profiles are accepted.
func checkColorProfile(source []byte) error {
	icc, err := extractICC(source)
	if err != nil || icc == nil {
		// An unreadable profile does not prevent the image from being read: it is treated as sRGB.
		return nil
	}
	p, err := parseICC(icc)
	if err != nil || p.SRGB || p.Space == "GRAY" {
		return nil
	}
	name := p.Description
	if name == "" {
		name = p.Space
	}
	return fmt.Errorf("%w: profile “%s”; export the photo in sRGB", app.ErrColorProfile, name)
}

// extractICC returns the raw ICC profile of a JPEG (APP2), a PNG (iCCP) or a TIFF (tag 34675).
func extractICC(b []byte) ([]byte, error) {
	switch {
	case len(b) > 3 && b[0] == 0xFF && b[1] == 0xD8:
		return jpegICC(b)
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return pngICC(b)
	case bytes.HasPrefix(b, []byte("II*\x00")), bytes.HasPrefix(b, []byte("MM\x00*")):
		return tiffICC(b)
	}
	return nil, nil
}

// jpegICC gathers the “ICC_PROFILE” chunks of the APP2 segments, in the order of their number.
func jpegICC(b []byte) ([]byte, error) {
	chunks := map[byte][]byte{}
	var count byte
	for i := 2; i+4 <= len(b); {
		if b[i] != 0xFF {
			return nil, errors.New("JPEG marker expected")
		}
		m := b[i+1]
		switch {
		case m == 0xFF:
			i++
			continue
		case m == 0xDA || m == 0xD9:
			i = len(b)
			continue
		case m >= 0xD0 && m <= 0xD7 || m == 0x01:
			i += 2
			continue
		}
		size := int(binary.BigEndian.Uint16(b[i+2:]))
		if size < 2 || i+2+size > len(b) {
			return nil, errors.New("truncated JPEG segment")
		}
		seg := b[i+4 : i+2+size]
		if m == 0xE2 && len(seg) > 14 && string(seg[:12]) == "ICC_PROFILE\x00" {
			chunks[seg[12]] = seg[14:]
			count = seg[13]
		}
		i += 2 + size
	}
	if len(chunks) == 0 {
		return nil, nil
	}
	var out []byte
	for n := byte(1); n <= count; n++ {
		c, ok := chunks[n]
		if !ok {
			return nil, errors.New("incomplete ICC profile")
		}
		out = append(out, c...)
	}
	return out, nil
}

// pngICC reads the iCCP block: name, null byte, compression method (0 = zlib), compressed profile.
func pngICC(b []byte) ([]byte, error) {
	for i := 8; i+12 <= len(b); {
		n := int(binary.BigEndian.Uint32(b[i:]))
		typ := string(b[i+4 : i+8])
		if n < 0 || i+12+n > len(b) {
			return nil, errors.New("truncated PNG block")
		}
		data := b[i+8 : i+8+n]
		switch typ {
		case "iCCP":
			z := bytes.IndexByte(data, 0)
			if z < 0 || z+2 > len(data) || data[z+1] != 0 {
				return nil, errors.New("invalid iCCP block")
			}
			r, err := zlib.NewReader(bytes.NewReader(data[z+2:]))
			if err != nil {
				return nil, err
			}
			defer r.Close()
			return io.ReadAll(io.LimitReader(r, 16<<20))
		case "IDAT", "IEND":
			return nil, nil
		}
		i += 12 + n
	}
	return nil, nil
}

// tiffICC reads the InterColorProfile tag (34675) of the first IFD.
func tiffICC(b []byte) ([]byte, error) {
	var order binary.ByteOrder = binary.LittleEndian
	if b[0] == 'M' {
		order = binary.BigEndian
	}
	if len(b) < 8 {
		return nil, errors.New("truncated TIFF")
	}
	ifd := int(order.Uint32(b[4:]))
	if ifd < 8 || ifd+2 > len(b) {
		return nil, errors.New("invalid TIFF IFD")
	}
	n := int(order.Uint16(b[ifd:]))
	for k := range n {
		e := ifd + 2 + 12*k
		if e+12 > len(b) {
			return nil, errors.New("truncated TIFF IFD")
		}
		if order.Uint16(b[e:]) != 34675 {
			continue
		}
		size, off := int(order.Uint32(b[e+4:])), int(order.Uint32(b[e+8:]))
		if size <= 4 || off < 0 || size > len(b) || off+size > len(b) {
			return nil, errors.New("invalid TIFF ICC profile")
		}
		return b[off : off+size], nil
	}
	return nil, nil
}

// sRGB primaries adapted to D50, as ICC profiles carry them (rXYZ, gXYZ, bXYZ).
var srgbPrimaries = [3][3]float64{
	{0.4361, 0.2225, 0.0139},
	{0.3851, 0.7169, 0.0971},
	{0.1431, 0.0606, 0.7141},
}

// parseICC reads the color space, the description and, for an RGB profile, its primaries: a profile
// whose primaries are those of sRGB is accepted whatever its name.
func parseICC(p []byte) (colorProfile, error) {
	if len(p) < 132 || string(p[36:40]) != "acsp" {
		return colorProfile{}, errors.New("invalid ICC profile")
	}
	out := colorProfile{Space: strings.TrimSpace(string(p[16:20]))}
	tags := map[string][]byte{}
	n := int(binary.BigEndian.Uint32(p[128:]))
	for k := range min(n, 200) {
		e := 132 + 12*k
		if e+12 > len(p) {
			break
		}
		off, size := int(binary.BigEndian.Uint32(p[e+4:])), int(binary.BigEndian.Uint32(p[e+8:]))
		if off < 0 || size < 0 || off+size > len(p) || off+size < off {
			continue
		}
		tags[string(p[e:e+4])] = p[off : off+size]
	}
	out.Description = iccText(tags["desc"])
	lower := strings.ToLower(out.Description)
	out.SRGB = out.Space == "RGB" && (strings.Contains(lower, "srgb") || strings.Contains(lower, "61966"))
	if out.Space == "RGB" {
		if prim, ok := iccPrimaries(tags); ok {
			out.SRGB = closeTo(prim, srgbPrimaries, 0.005)
		}
	}
	return out, nil
}

func iccPrimaries(tags map[string][]byte) ([3][3]float64, bool) {
	var out [3][3]float64
	for i, sig := range []string{"rXYZ", "gXYZ", "bXYZ"} {
		t := tags[sig]
		if len(t) < 20 || string(t[:4]) != "XYZ " {
			return out, false
		}
		for j := range 3 {
			out[i][j] = float64(int32(binary.BigEndian.Uint32(t[8+4*j:]))) / 65536
		}
	}
	return out, true
}

func closeTo(a, b [3][3]float64, tol float64) bool {
	for i := range 3 {
		for j := range 3 {
			if math.Abs(a[i][j]-b[i][j]) > tol {
				return false
			}
		}
	}
	return true
}

// iccText reads a “desc” description (ICC v2, ASCII) or “mluc” (ICC v4, UTF-16 BE, first record).
func iccText(t []byte) string {
	switch {
	case len(t) >= 12 && string(t[:4]) == "desc":
		n := int(binary.BigEndian.Uint32(t[8:]))
		if n <= 0 || 12+n > len(t) {
			return ""
		}
		return strings.TrimRight(string(t[12:12+n]), "\x00")
	case len(t) >= 28 && string(t[:4]) == "mluc":
		if binary.BigEndian.Uint32(t[8:]) == 0 {
			return ""
		}
		size, off := int(binary.BigEndian.Uint32(t[20:])), int(binary.BigEndian.Uint32(t[24:]))
		if size < 2 || off < 0 || off+size > len(t) {
			return ""
		}
		u := make([]uint16, size/2)
		for i := range u {
			u[i] = binary.BigEndian.Uint16(t[off+2*i:])
		}
		return strings.TrimRight(string(utf16.Decode(u)), "\x00")
	}
	return ""
}
