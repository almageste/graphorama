package domain

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
)

// MaxWebFileBytes bounds a web file, which is read whole before it is published. The largest size,
// compressed, weighs a few megabytes at most: a heavier file is an original.
const MaxWebFileBytes = 12 << 20

// MaxCleanFileBytes bounds the private copy without a watermark (F-93), compressed less than a web file.
const MaxCleanFileBytes = 32 << 20

// WebHeightTolerance is the allowed difference in height, in pixels, between a web file and the
// height computed by HeightFor: each size is reduced from the previous one, so rounding may differ
// by one pixel.
const WebHeightTolerance = 2

// JPEGInfo sums up a JPEG read from its first to its last byte.
type JPEGInfo struct {
	Width, Height int
	// Metadata lists the metadata segments found (“APP1”… “APP15”, “COM”): EXIF and GPS, XMP, IPTC,
	// ICC profile, comment. APP0 (JFIF) carries none.
	Metadata []string
}

var ErrNotJPEG = errors.New("not a readable JPEG")

// ParseJPEG walks through the segments of a whole JPEG, those between two scans of a progressive
// image included. The file must stop right after its end marker: a truncated file, or data added
// after the image (another file, metadata out of reach of the readers of headers), wraps ErrNotJPEG.
// No image is decoded (F-22: no server-side processing).
func ParseJPEG(file []byte) (JPEGInfo, error) {
	var h JPEGInfo
	scans := 0
	if len(file) < 4 || file[0] != 0xFF || file[1] != 0xD8 {
		return h, ErrNotJPEG
	}
	for i := 2; ; {
		if i+2 > len(file) {
			return h, fmt.Errorf("truncated: %w", ErrNotJPEG)
		}
		if file[i] != 0xFF {
			return h, fmt.Errorf("marker expected at byte %d: %w", i, ErrNotJPEG)
		}
		m := file[i+1]
		switch {
		case m == 0xFF: // padding byte
			i++
			continue
		case m == 0x01 || (m >= 0xD0 && m <= 0xD7): // markers without a length (TEM, RSTn)
			i += 2
			continue
		case m == 0xD9 && scans > 0: // EOI
			if extra := len(file) - (i + 2); extra > 0 {
				return h, fmt.Errorf("%d bytes after the end of the image: %w", extra, ErrNotJPEG)
			}
			return h, nil
		case m == 0xD8 || m == 0xD9: // second SOI, or EOI before the image
			return h, fmt.Errorf("marker %#02x unexpected: %w", m, ErrNotJPEG)
		}
		if i+4 > len(file) {
			return h, fmt.Errorf("truncated: %w", ErrNotJPEG)
		}
		size := int(binary.BigEndian.Uint16(file[i+2:]))
		if size < 2 || i+2+size > len(file) {
			return h, fmt.Errorf("segment %#02x incomplete at byte %d: %w", m, i, ErrNotJPEG)
		}
		seg := file[i+4 : i+2+size]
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
		if m == 0xDA { // SOS: the compressed data follows its fileer
			if h.Width == 0 || h.Height == 0 {
				return h, fmt.Errorf("missing dimensions: %w", ErrNotJPEG)
			}
			scans++
			i = endOfScan(file, i)
		}
	}
}

// endOfScan returns the position of the first marker after the compressed data that starts at i: in
// it, 0xFF is always followed by 0x00 or by a restart marker.
func endOfScan(b []byte, i int) int {
	for ; i+1 < len(b); i++ {
		if b[i] == 0xFF && b[i+1] != 0x00 && (b[i+1] < 0xD0 || b[i+1] > 0xD7) {
			return i
		}
	}
	return len(b)
}

// isStartOfFrame recognizes the SOF0 to SOF15 markers, except DHT (C4), JPG (C8) and DAC (CC).
func isStartOfFrame(m byte) bool {
	return m >= 0xC0 && m <= 0xCF && m != 0xC4 && m != 0xC8 && m != 0xCC
}

// ErrInvalidWebFile reports a web file that is not one (S-02): unreadable, larger than its size, or
// carrying metadata.
var ErrInvalidWebFile = errors.New("web file refused")

// CheckWebFile checks a photo's web file of width w: a complete JPEG without metadata, no wider than the requested size nor the original, and no taller than its proportions (S-01, S-02).
// It is the last line of defence if a client sends the original.
func (p Photo) CheckWebFile(w int, file []byte) error {
	_, err := p.checkFile(w, file, MaxWebFileBytes)
	return err
}

// CheckCleanFile checks the private copy without a watermark (F-93): like a web file of the largest
// size, whose width it must have, since the web files are made from it.
func (p Photo) CheckCleanFile(file []byte) error {
	w := slices.Max(WebWidths)
	h, err := p.checkFile(w, file, MaxCleanFileBytes)
	if err == nil && h.Width != p.DisplayWidth(w) {
		return fmt.Errorf("%w: copy without a watermark %d px wide instead of %d", ErrInvalidWebFile, h.Width, p.DisplayWidth(w))
	}
	return err
}

func (p Photo) checkFile(w int, file []byte, maxBytes int) (JPEGInfo, error) {
	if len(file) > maxBytes {
		return JPEGInfo{}, fmt.Errorf("%w: more than %d MB", ErrInvalidWebFile, maxBytes>>20)
	}
	h, err := ParseJPEG(file)
	switch {
	case err != nil:
		return h, fmt.Errorf("%w: %v", ErrInvalidWebFile, err)
	case len(h.Metadata) > 0:
		return h, fmt.Errorf("%w: metadata present (%v)", ErrInvalidWebFile, h.Metadata)
	case h.Width > p.DisplayWidth(w) || h.Height > p.HeightFor(w)+WebHeightTolerance:
		return h, fmt.Errorf("%w: %d × %d px for size %d (at most %d × %d)", ErrInvalidWebFile,
			h.Width, h.Height, w, p.DisplayWidth(w), p.HeightFor(w))
	}
	return h, nil
}
