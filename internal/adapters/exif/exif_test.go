package exif

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
	"math"
	"testing"
	"time"
)

// tiffBuilder writes a minimal TIFF block: IFD0, EXIF IFD and optional GPS IFD.
type field struct {
	tag, typ uint16
	value    any // string, uint16, uint32, [2]uint32 (rational)
}

func buildTIFF(order binary.AppendByteOrder, ifd0, exifIFD []field, gps bool) []byte {
	var buf bytes.Buffer
	if order.String() == binary.LittleEndian.String() {
		buf.WriteString("II")
	} else {
		buf.WriteString("MM")
	}
	_ = binary.Write(&buf, order.(binary.ByteOrder), uint16(42))
	_ = binary.Write(&buf, order.(binary.ByteOrder), uint32(8))
	// Layout: IFD0 at 8, then EXIF IFD, GPS IFD, then the long data.
	ifdSize := func(n int) int { return 2 + 12*n + 4 }
	n0 := len(ifd0) + 1
	if gps {
		n0++
	}
	exifAt := 8 + ifdSize(n0)
	gpsAt := exifAt + ifdSize(len(exifIFD))
	dataAt := gpsAt + ifdSize(1)
	var data bytes.Buffer
	write := func(fields []field) {
		_ = binary.Write(&buf, order.(binary.ByteOrder), uint16(len(fields)))
		for _, f := range fields {
			_ = binary.Write(&buf, order.(binary.ByteOrder), f.tag)
			_ = binary.Write(&buf, order.(binary.ByteOrder), f.typ)
			var raw []byte
			switch v := f.value.(type) {
			case string:
				raw = append([]byte(v), 0)
			case uint16:
				raw = order.AppendUint16(nil, v)
			case uint32:
				raw = order.AppendUint32(nil, v)
			case [2]uint32:
				raw = order.AppendUint32(order.AppendUint32(nil, v[0]), v[1])
			case float64:
				raw = order.AppendUint64(nil, math.Float64bits(v))
			}
			count := uint32(len(raw))
			switch f.typ {
			case 3:
				count = uint32(len(raw) / 2)
			case 4:
				count = uint32(len(raw) / 4)
			case 5, 12:
				count = uint32(len(raw) / 8)
			}
			_ = binary.Write(&buf, order.(binary.ByteOrder), count)
			if len(raw) <= 4 {
				buf.Write(append(raw, make([]byte, 4-len(raw))...))
			} else {
				_ = binary.Write(&buf, order.(binary.ByteOrder), uint32(dataAt+data.Len()))
				data.Write(raw)
			}
		}
		_ = binary.Write(&buf, order.(binary.ByteOrder), uint32(0))
	}
	fields0 := append(append([]field{}, ifd0...), field{tagExifIFD, 4, uint32(exifAt)})
	if gps {
		fields0 = append(fields0, field{tagGPSIFD, 4, uint32(gpsAt)})
	}
	write(fields0)
	write(exifIFD)
	write([]field{{0x0002, 5, [2]uint32{45, 1}}}) // GPSLatitude (dummy)
	buf.Write(data.Bytes())
	return buf.Bytes()
}

// withAPP1 inserts an APP1 “Exif” segment into a JPEG.
func withAPP1(jpg, tiff []byte) []byte {
	seg := append([]byte("Exif\x00\x00"), tiff...)
	out := append([]byte{}, jpg[:2]...)
	out = append(out, 0xFF, 0xE1, byte((len(seg)+2)>>8), byte(len(seg)+2))
	out = append(out, seg...)
	return append(out, jpg[2:]...)
}

func smallJPEG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 16, 8)), nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func g9(order binary.AppendByteOrder, gps bool) []byte {
	return buildTIFF(order,
		[]field{{tagMake, 2, "Panasonic"}, {tagModel, 2, "DC-G9"}, {tagOrientation, 3, uint16(6)}},
		[]field{
			{tagExposureTime, 5, [2]uint32{10, 2500}}, {tagFNumber, 5, [2]uint32{56, 10}}, {tagISO, 3, uint16(200)},
			{tagDateTimeOriginal, 2, "2026:10:12 08:30:00"}, {tagOffsetOriginal, 2, "+02:00"},
			{tagFocalLength, 5, [2]uint32{250, 10}}, {tagLensMake, 2, "LEICA"}, {tagLensModel, 2, "LEICA DG 12-60/F2.8-4.0"},
		}, gps)
}

func TestReadJPEG(t *testing.T) {
	for name, order := range map[string]binary.AppendByteOrder{"Intel": binary.LittleEndian, "Motorola": binary.BigEndian} {
		md, err := Reader{}.Read(withAPP1(smallJPEG(t), g9(order, true)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		tech := md.Technical
		if tech.Camera != "Panasonic DC-G9" || tech.Lens != "LEICA DG 12-60/F2.8-4.0" || tech.FocalMM != 25 ||
			tech.Aperture != 5.6 || tech.Shutter != "1/250" || tech.ISO != 200 || md.Orientation != 6 || !md.HasGPS {
			t.Errorf("%s: %+v", name, md)
		}
		want := time.Date(2026, 10, 12, 6, 30, 0, 0, time.UTC)
		if md.TakenAt == nil || !md.TakenAt.Equal(want) {
			t.Errorf("%s: date %v, want %v", name, md.TakenAt, want)
		}
	}
}

// The date keeps the camera's time zone: the day and year displayed are those of the shot, not
// those of UTC (F-04).
func TestParseDateKeepsLocalWallClock(t *testing.T) {
	cases := []struct {
		date, offset string
		wantDay      string
		wantInstant  time.Time
	}{
		{"2026:10:12 00:30:00", "+02:00", "2026-10-12 00:30", time.Date(2026, 10, 11, 22, 30, 0, 0, time.UTC)},
		{"2026:12:31 23:30:00", "-05:00", "2026-12-31 23:30", time.Date(2027, 1, 1, 4, 30, 0, 0, time.UTC)},
		{"2026:07:01 12:00:00", "+05:45", "2026-07-01 12:00", time.Date(2026, 7, 1, 6, 15, 0, 0, time.UTC)},
		{"2026:07:01 00:10:00", "", "2026-07-01 00:10", time.Date(2026, 7, 1, 0, 10, 0, 0, time.UTC)},
	}
	for _, c := range cases {
		got := parseDate(c.date, c.offset)
		if got == nil || got.Format("2006-01-02 15:04") != c.wantDay || !got.Equal(c.wantInstant) {
			t.Errorf("%s %s: %v, want %s (%v)", c.date, c.offset, got, c.wantDay, c.wantInstant)
		}
	}
}

func TestReadTIFFAndEmpty(t *testing.T) {
	md, err := Reader{}.Read(g9(binary.LittleEndian, false))
	if err != nil || md.Technical.ISO != 200 || md.HasGPS {
		t.Errorf("TIFF: %+v, %v", md, err)
	}
	md, err = Reader{}.Read(smallJPEG(t))
	if err != nil || md.Technical.Camera != "" || md.TakenAt != nil {
		t.Errorf("JPEG without EXIF: %+v, %v", md, err)
	}
	if _, err := (Reader{}).Read([]byte("GIF89a")); err == nil {
		t.Error("unknown format accepted")
	}
}

// Some software (Pillow…) writes reals as DOUBLE instead of RATIONAL.
func TestDoubleValues(t *testing.T) {
	tiff := buildTIFF(binary.BigEndian, []field{{tagMake, 2, "Panasonic"}}, []field{
		{tagExposureTime, 12, 0.004}, {tagFNumber, 12, 5.6}, {tagFocalLength, 12, 25.0}, {tagISO, 3, uint16(200)},
	}, false)
	md, err := Reader{}.Read(withAPP1(smallJPEG(t), tiff))
	if err != nil || md.Technical.Shutter != "1/250" || md.Technical.Aperture != 5.6 || md.Technical.FocalMM != 25 {
		t.Errorf("%+v, %v", md.Technical, err)
	}
}

func TestFormatShutter(t *testing.T) {
	cases := map[[2]float64]string{{1, 250}: "1/250", {10, 2500}: "1/250", {1, 3}: "1/3", {4, 10}: "0.4", {15, 1}: "15", {25, 10}: "2.5", {1, 8000}: "1/8000"}
	for in, want := range cases {
		if got := formatShutter(in[0] / in[1]); got != want {
			t.Errorf("%v/%v: %q, want %q", in[0], in[1], got, want)
		}
	}
}

func TestJoinMake(t *testing.T) {
	cases := [][3]string{{"Panasonic", "DC-G9", "Panasonic DC-G9"}, {"Canon", "Canon EOS R6", "Canon EOS R6"}, {"NIKON CORPORATION", "NIKON Z 6", "NIKON Z 6"}, {"", "X100V", "X100V"}, {"FUJIFILM", "", "FUJIFILM"}}
	for _, c := range cases {
		if got := joinMake(c[0], c[1]); got != c[2] {
			t.Errorf("%q + %q = %q", c[0], c[1], got)
		}
	}
}

// A truncated or booby-trapped file must never make the reader panic.
func FuzzRead(f *testing.F) {
	f.Add(g9(binary.LittleEndian, true))
	f.Add(g9(binary.BigEndian, false))
	f.Add([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x08, 'E', 'x', 'i', 'f', 0, 0})
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = Reader{}.Read(b)
		_, _ = Reader{}.Read(append([]byte{0xFF, 0xD8, 0xFF, 0xE1, byte((len(b) + 8) >> 8), byte(len(b) + 8), 'E', 'x', 'i', 'f', 0, 0}, b...))
	})
}

func TestTruncated(t *testing.T) {
	full := withAPP1(smallJPEG(t), g9(binary.LittleEndian, true))
	for i := range len(full) {
		_, _ = Reader{}.Read(full[:i])
	}
}
