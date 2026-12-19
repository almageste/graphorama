// Package exif reads the shooting metadata of a JPEG or TIFF file (F-21), in pure Go and without
// dependencies. It only reads the fields used by the technical details: camera, lens, focal length,
// aperture, shutter speed, ISO, date, orientation. GPS coordinates are never read: only their
// presence is reported.
package exif

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/app"
)

// Reader implements app.ExifReader.
type Reader struct{}

var _ app.ExifReader = Reader{}

// Tags read (EXIF 2.32 / TIFF 6.0 standard).
const (
	tagMake             = 0x010F
	tagModel            = 0x0110
	tagOrientation      = 0x0112
	tagExifIFD          = 0x8769
	tagGPSIFD           = 0x8825
	tagExposureTime     = 0x829A
	tagFNumber          = 0x829D
	tagISO              = 0x8827
	tagDateTimeOriginal = 0x9003
	tagOffsetOriginal   = 0x9011
	tagFocalLength      = 0x920A
	tagLensMake         = 0xA433
	tagLensModel        = 0xA434
)

var errMalformed = errors.New("malformed EXIF")

func (Reader) Read(source []byte) (app.PhotoMetadata, error) {
	tiff, err := findTIFF(source)
	if err != nil || tiff == nil {
		return app.PhotoMetadata{}, err
	}
	return parse(tiff)
}

// findTIFF returns the TIFF block of the metadata: APP1 “Exif” segment of a JPEG, or the file
// itself for a TIFF. nil if the file has no EXIF.
func findTIFF(b []byte) ([]byte, error) {
	switch {
	case len(b) >= 4 && (string(b[:4]) == "II*\x00" || string(b[:4]) == "MM\x00*"):
		return b, nil
	case len(b) >= 2 && b[0] == 0xFF && b[1] == 0xD8:
		for i := 2; i+4 <= len(b); {
			if b[i] != 0xFF {
				return nil, fmt.Errorf("JPEG: %w", errMalformed)
			}
			marker := b[i+1]
			if marker == 0xFF { // padding byte
				i++
				continue
			}
			if marker == 0xD9 || marker == 0xDA { // end of image or start of the data: no more headers
				return nil, nil
			}
			if marker >= 0xD0 && marker <= 0xD7 || marker == 0x01 {
				i += 2
				continue
			}
			size := int(binary.BigEndian.Uint16(b[i+2:]))
			if size < 2 || i+2+size > len(b) {
				return nil, fmt.Errorf("JPEG: %w", errMalformed)
			}
			seg := b[i+4 : i+2+size]
			if marker == 0xE1 && bytes.HasPrefix(seg, []byte("Exif\x00\x00")) {
				return seg[6:], nil
			}
			i += 2 + size
		}
		return nil, nil
	}
	return nil, app.ErrUnsupportedImage
}

type ifdReader struct {
	b     []byte
	order binary.ByteOrder
}

type entry struct {
	tag, typ uint16
	count    uint32
	value    []byte // data (in place or at the offset), already bounded
}

// sizes of the TIFF types: BYTE, ASCII, SHORT, LONG, RATIONAL, SBYTE, UNDEFINED, SSHORT, SLONG,
// SRATIONAL, FLOAT, DOUBLE.
var typeSize = map[uint16]int{1: 1, 2: 1, 3: 2, 4: 4, 5: 8, 6: 1, 7: 1, 8: 2, 9: 4, 10: 8, 11: 4, 12: 8}

// maxEntries bounds the reading of an IFD: a booby-trapped file must not make the reader loop.
const maxEntries = 1000

func (r ifdReader) ifd(offset uint32) ([]entry, error) {
	if uint64(offset)+2 > uint64(len(r.b)) {
		return nil, errMalformed
	}
	n := int(r.order.Uint16(r.b[offset:]))
	if n > maxEntries || int(offset)+2+12*n > len(r.b) {
		return nil, errMalformed
	}
	out := make([]entry, 0, n)
	for k := range n {
		p := r.b[int(offset)+2+12*k:]
		e := entry{tag: r.order.Uint16(p), typ: r.order.Uint16(p[2:]), count: r.order.Uint32(p[4:])}
		size, ok := typeSize[e.typ]
		if !ok || e.count > 1<<20 {
			continue // unknown type: ignored
		}
		total := uint64(size) * uint64(e.count)
		if total <= 4 {
			e.value = p[8 : 8+total]
		} else {
			off := uint64(r.order.Uint32(p[8:]))
			if off+total > uint64(len(r.b)) {
				continue // value outside the block: ignored
			}
			e.value = r.b[off : off+total]
		}
		out = append(out, e)
	}
	return out, nil
}

func (r ifdReader) ascii(e entry) string {
	if e.typ != 2 {
		return ""
	}
	return strings.TrimSpace(strings.TrimRight(string(e.value), "\x00 "))
}

func (r ifdReader) uint(e entry) (uint32, bool) {
	switch {
	case e.typ == 3 && len(e.value) >= 2:
		return uint32(r.order.Uint16(e.value)), true
	case e.typ == 4 && len(e.value) >= 4:
		return r.order.Uint32(e.value), true
	}
	return 0, false
}

// rational returns the first rational (numerator, denominator). number reads a real value: RATIONAL
// (5) or SRATIONAL (10) in cameras, FLOAT (11) or DOUBLE (12) in some software.
func (r ifdReader) number(e entry) (float64, bool) {
	var v float64
	switch {
	case e.typ == 5 && len(e.value) >= 8:
		num, den := r.order.Uint32(e.value), r.order.Uint32(e.value[4:])
		if den == 0 {
			return 0, false
		}
		v = float64(num) / float64(den)
	case e.typ == 10 && len(e.value) >= 8:
		num, den := int32(r.order.Uint32(e.value)), int32(r.order.Uint32(e.value[4:]))
		if den == 0 {
			return 0, false
		}
		v = float64(num) / float64(den)
	case e.typ == 11 && len(e.value) >= 4:
		v = float64(math.Float32frombits(r.order.Uint32(e.value)))
	case e.typ == 12 && len(e.value) >= 8:
		v = math.Float64frombits(r.order.Uint64(e.value))
	default:
		return 0, false
	}
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v > 1e6 {
		return 0, false
	}
	return v, true
}

func parse(b []byte) (app.PhotoMetadata, error) {
	var md app.PhotoMetadata
	if len(b) < 8 {
		return md, errMalformed
	}
	r := ifdReader{b: b}
	switch string(b[:2]) {
	case "II":
		r.order = binary.LittleEndian
	case "MM":
		r.order = binary.BigEndian
	default:
		return md, errMalformed
	}
	if r.order.Uint16(b[2:]) != 42 {
		return md, errMalformed
	}
	ifd0, err := r.ifd(r.order.Uint32(b[4:]))
	if err != nil {
		return md, err
	}
	var make_, model, lensMake, lensModel, date, offset string
	var exifOffset uint32
	for _, e := range ifd0 {
		switch e.tag {
		case tagMake:
			make_ = r.ascii(e)
		case tagModel:
			model = r.ascii(e)
		case tagOrientation:
			if v, ok := r.uint(e); ok && v >= 1 && v <= 8 {
				md.Orientation = int(v)
			}
		case tagExifIFD:
			exifOffset, _ = r.uint(e)
		case tagGPSIFD:
			md.HasGPS = true // presence only: the coordinates are never read (F-21)
		}
	}
	if exifOffset != 0 {
		sub, err := r.ifd(exifOffset)
		if err != nil {
			return md, fmt.Errorf("EXIF IFD: %w", err)
		}
		for _, e := range sub {
			switch e.tag {
			case tagExposureTime:
				if v, ok := r.number(e); ok {
					md.Technical.Shutter = formatShutter(v)
				}
			case tagFNumber:
				if v, ok := r.number(e); ok {
					md.Technical.Aperture = round1(v)
				}
			case tagFocalLength:
				if v, ok := r.number(e); ok {
					md.Technical.FocalMM = round1(v)
				}
			case tagISO:
				if v, ok := r.uint(e); ok {
					md.Technical.ISO = int(v)
				}
			case tagDateTimeOriginal:
				date = r.ascii(e)
			case tagOffsetOriginal:
				offset = r.ascii(e)
			case tagLensMake:
				lensMake = r.ascii(e)
			case tagLensModel:
				lensModel = r.ascii(e)
			}
		}
	}
	md.Technical.Camera = joinMake(make_, model)
	md.Technical.Lens = joinMake(lensMake, lensModel)
	md.TakenAt = parseDate(date, offset)
	return md, nil
}

// joinMake avoids “Panasonic Panasonic DC-G9” when the model repeats the make.
func joinMake(mk, model string) string {
	switch {
	case model == "":
		return mk
	case mk == "" || len(strings.Fields(mk)) == 0 || strings.HasPrefix(strings.ToLower(model), strings.ToLower(strings.Fields(mk)[0])):
		return model
	}
	return mk + " " + model
}

// formatShutter writes a shutter speed as a photographer would: “1/250”, “1/2.5” becomes “0.4”,
// “15” for a long exposure.
func formatShutter(v float64) string {
	if v < 1 {
		inv := 1 / v
		if math.Abs(inv-math.Round(inv)) < 0.05*inv || inv >= 10 {
			return "1/" + strconv.Itoa(int(math.Round(inv)))
		}
		return strconv.FormatFloat(round1(v), 'f', -1, 64)
	}
	return strconv.FormatFloat(round1(v), 'f', -1, 64)
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

// parseDate reads “2026:10:12 08:30:00”. With a time offset (OffsetTimeOriginal), the date keeps
// that zone: the wall-clock time of the shot remains the one displayed (F-04). Without an offset,
// the time is that of the camera, stored as is in UTC.
func parseDate(date, offset string) *time.Time {
	if len(date) < 19 {
		return nil
	}
	loc := time.UTC
	if t, err := time.Parse("-07:00", offset); err == nil {
		_, sec := t.Zone()
		loc = time.FixedZone(offset, sec)
	}
	t, err := time.ParseInLocation("2006:01:02 15:04:05", date[:19], loc)
	if err != nil || t.Year() < 1900 {
		return nil
	}
	return &t
}
