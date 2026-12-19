package domain

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// MaxWebHeaderBytes bounds how much of a web file's header is read. A file produced by the CLI only
// has its tables before the image, a few kilobytes: a longer header carries metadata (EXIF with a
// thumbnail, XMP, ICC profile).
const MaxWebHeaderBytes = 64 << 10

// WebHeightTolerance is the allowed difference in height, in pixels, between a web file and the
// height computed by HeightFor: each size is reduced from the previous one, so rounding may differ
// by one pixel.
const WebHeightTolerance = 2

// JPEGHeader sums up the header of a JPEG, up to the start of the image data.
type JPEGHeader struct {
	Width, Height int
	// Metadata lists the metadata segments found (“APP1”… “APP15”, “COM”): EXIF and GPS, XMP, IPTC,
	// ICC profile, comment. APP0 (JFIF) carries none.
	Metadata []string
}

var ErrNotJPEG = errors.New("not a readable JPEG")

// ParseJPEGHeader reads the header of a JPEG up to the first image data segment (SOS). head may be
// only the start of the file, but the whole header must fit in it: otherwise the error wraps
// ErrNotJPEG. No image is decoded (F-22: no server-side processing).
func ParseJPEGHeader(head []byte) (JPEGHeader, error) {
	var h JPEGHeader
	if len(head) < 4 || head[0] != 0xFF || head[1] != 0xD8 {
		return h, ErrNotJPEG
	}
	for i := 2; ; {
		if i+2 > len(head) {
			return h, fmt.Errorf("incomplete header: %w", ErrNotJPEG)
		}
		if head[i] != 0xFF {
			return h, fmt.Errorf("marker expected at byte %d: %w", i, ErrNotJPEG)
		}
		m := head[i+1]
		switch {
		case m == 0xFF: // padding byte
			i++
			continue
		case m == 0x01 || (m >= 0xD0 && m <= 0xD7): // markers without a length (TEM, RSTn)
			i += 2
			continue
		case m == 0xD8 || m == 0xD9: // SOI or EOI before the image
			return h, fmt.Errorf("marker %#02x unexpected: %w", m, ErrNotJPEG)
		case m == 0xDA: // SOS: the image data starts, the header is complete
			if h.Width == 0 || h.Height == 0 {
				return h, fmt.Errorf("missing dimensions: %w", ErrNotJPEG)
			}
			return h, nil
		}
		if i+4 > len(head) {
			return h, fmt.Errorf("incomplete header: %w", ErrNotJPEG)
		}
		size := int(binary.BigEndian.Uint16(head[i+2:]))
		if size < 2 || i+2+size > len(head) {
			return h, fmt.Errorf("segment %#02x incomplete at byte %d: %w", m, i, ErrNotJPEG)
		}
		seg := head[i+4 : i+2+size]
		switch {
		case isStartOfFrame(m):
			if len(seg) < 5 {
				return h, fmt.Errorf("image segment too short: %w", ErrNotJPEG)
			}
			h.Height = int(binary.BigEndian.Uint16(seg[1:]))
			h.Width = int(binary.BigEndian.Uint16(seg[3:]))
		case m >= 0xE1 && m <= 0xEF:
			h.Metadata = append(h.Metadata, fmt.Sprintf("APP%d", m-0xE0))
		case m == 0xFE:
			h.Metadata = append(h.Metadata, "COM")
		}
		i += 2 + size
	}
}

// isStartOfFrame recognizes the SOF0 to SOF15 markers, except DHT (C4), JPG (C8) and DAC (CC).
func isStartOfFrame(m byte) bool {
	return m >= 0xC0 && m <= 0xCF && m != 0xC4 && m != 0xC8 && m != 0xCC
}

// ErrInvalidWebFile reports a web file that is not one (S-02): unreadable, larger than its size, or
// carrying metadata.
var ErrInvalidWebFile = errors.New("web file refused")

// CheckWebFile checks the header of a photo's web file of width w: a JPEG without metadata, no
// wider than the requested size nor the original, and no taller than its proportions (S-01, S-02).
// It is the last line of defence if a client sends the original.
func (p Photo) CheckWebFile(w int, head []byte) error {
	h, err := ParseJPEGHeader(head)
	switch {
	case err != nil:
		return fmt.Errorf("%w: %v", ErrInvalidWebFile, err)
	case len(h.Metadata) > 0:
		return fmt.Errorf("%w: metadata present (%v)", ErrInvalidWebFile, h.Metadata)
	case h.Width > p.DisplayWidth(w) || h.Height > p.HeightFor(w)+WebHeightTolerance:
		return fmt.Errorf("%w: %d × %d px for size %d (at most %d × %d)", ErrInvalidWebFile,
			h.Width, h.Height, w, p.DisplayWidth(w), p.HeightFor(w))
	}
	return nil
}
